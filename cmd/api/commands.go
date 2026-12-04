package main

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"syscall"

	"github.com/go-logr/logr"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/penny-labs/pennyos-api/internal/config"
	"github.com/penny-labs/pennyos-api/internal/database"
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
	root.AddCommand(serveCommand, migrate)
	return root
}

func serve(parent context.Context, cfg config.Config, logger logr.Logger) error {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	defer stop()
	var checkReady func(context.Context) error
	if cfg.Database != nil {
		pool, err := pgxpool.NewWithConfig(ctx, cfg.Database)
		if err != nil {
			logger.Error(errors.New("could not initialize PostgreSQL pool"), "initialize database")
			return errExecutionFailed
		}
		defer pool.Close()
		checkReady = func(ctx context.Context) error {
			return database.CheckReady(ctx, pool)
		}
	}
	if err := server.New(cfg.HTTPAddr, logger, checkReady).Run(ctx); err != nil {
		logger.Error(err, "HTTP server failed", "addr", cfg.HTTPAddr)
		return errExecutionFailed
	}
	return nil
}
