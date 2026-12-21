package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/go-logr/logr"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/penny-labs/pennyos-api/internal/config"
	"github.com/penny-labs/pennyos-api/internal/database"
	"github.com/penny-labs/pennyos-api/internal/finance"
	"github.com/penny-labs/pennyos-api/internal/identity"
	"github.com/penny-labs/pennyos-api/internal/server"
	"github.com/spf13/cobra"
)

var (
	errExecutionFailed = errors.New("command execution failed")
	errInvalidCommand  = errors.New("run pennyos-api --help for usage")
)

func newRootCommand(logger logr.Logger) *cobra.Command {
	var cfg config.Config
	loadConfig := func(_ *cobra.Command, _ []string) error {
		var err error
		cfg, err = config.Load()
		if err != nil {
			logger.Error(err, "load configuration")
			return errExecutionFailed
		}
		return nil
	}
	root := &cobra.Command{
		Use:           "pennyos-api",
		Short:         "PennyOS API and database commands",
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	serveCommand := &cobra.Command{
		Use:     "serve",
		Short:   "Run the PennyOS HTTP API",
		Args:    cobra.NoArgs,
		PreRunE: loadConfig,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return serve(cmd.Context(), cfg, logger)
		},
	}
	migrate := &cobra.Command{
		Use:   "migrate",
		Short: "Manage PostgreSQL schema migrations",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			return errInvalidCommand
		},
	}
	migrate.AddCommand(&cobra.Command{
		Use:     "up",
		Short:   "Apply pending PostgreSQL migrations",
		Args:    cobra.NoArgs,
		PreRunE: loadConfig,
		RunE: func(_ *cobra.Command, _ []string) error {
			if err := database.MigrateUp(cfg.Database); err != nil {
				logger.Error(err, "apply database migrations")
				return errExecutionFailed
			}
			logger.Info("database migrations are up to date")
			return nil
		},
	})
	migrate.AddCommand(&cobra.Command{
		Use:     "provision-runtime",
		Short:   "Set up the restricted database role using a password read from stdin",
		Args:    cobra.NoArgs,
		PreRunE: loadConfig,
		RunE: func(cmd *cobra.Command, _ []string) error {
			value, err := io.ReadAll(io.LimitReader(cmd.InOrStdin(), 1025))
			if err != nil || len(value) > 1024 {
				return errors.New("could not read the database runtime password")
			}
			return database.ProvisionRuntime(cmd.Context(), cfg.Database, strings.TrimSuffix(string(value), "\n"))
		},
	})
	accounts := &cobra.Command{Use: "accounts", Short: "Manage local account setup"}
	for _, op := range []string{"create", "reset"} {
		accounts.AddCommand(&cobra.Command{
			Use:     op + " EMAIL",
			Short:   "Issue a one-time local account setup token",
			Args:    cobra.ExactArgs(1),
			PreRunE: loadConfig,
			RunE: func(cmd *cobra.Command, args []string) error {
				if cfg.Database == nil {
					return errors.New("PENNYOS_DATABASE_URL is required for account setup")
				}
				pool, err := openRuntimePool(cmd.Context(), cfg)
				if err != nil {
					return err
				}
				defer pool.Close()
				service, err := identity.New(pool, cfg.SecretKey, cfg.AuthOrigin)
				if err != nil {
					return err
				}
				token, err := service.IssueSetup(cmd.Context(), args[0], op == "reset")
				if err != nil {
					return errors.New("could not issue setup token for the requested account and operation")
				}
				_, err = fmt.Fprintln(cmd.OutOrStdout(), token)
				return err
			},
		})
	}
	root.AddCommand(serveCommand, migrate, accounts)
	return root
}

func serve(parent context.Context, cfg config.Config, logger logr.Logger) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	var checkReady func(context.Context) error
	var api http.Handler
	if cfg.Database != nil {
		pool, err := openRuntimePool(ctx, cfg)
		if err != nil {
			logger.Error(errors.New("could not initialize PostgreSQL pool"), "initialize database")
			return errExecutionFailed
		}
		defer pool.Close()
		if len(cfg.SecretKey) != 0 {
			service, err := identity.New(pool, cfg.SecretKey, cfg.AuthOrigin)
			if err != nil {
				return err
			}
			router := service.Handler()
			finance.Register(router, service)
			go finance.ExpireUploads(ctx, pool, logger)
			api = router
			checkReady = func(ctx context.Context) error {
				return database.CheckReady(ctx, pool)
			}
		}
	}
	if err := server.New(cfg.HTTPAddr, logger, checkReady, api).Run(ctx); err != nil {
		logger.Error(err, "HTTP server failed", "addr", cfg.HTTPAddr)
		return errExecutionFailed
	}
	return nil
}

func openRuntimePool(ctx context.Context, cfg config.Config) (*pgxpool.Pool, error) {
	poolConfig := cfg.Database.Copy()
	poolConfig.AfterConnect = database.CheckRuntime
	return pgxpool.NewWithConfig(ctx, poolConfig)
}
