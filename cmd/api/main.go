package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/go-logr/zapr"
	"github.com/penny-labs/pennyos-api/internal/config"
	"github.com/penny-labs/pennyos-api/internal/server"
	"go.uber.org/zap"
)

func main() {
	os.Exit(run())
}

func run() int {
	zapLogger, err := zap.NewProduction()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pennyos-api: initialize logger: %v\n", err)
		return 1
	}
	defer func() { _ = zapLogger.Sync() }()
	logger := zapr.NewLogger(zapLogger).WithName("pennyos-api")

	cfg, err := config.Load()
	if err != nil {
		logger.Error(err, "load configuration")
		return 1
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := server.New(cfg.HTTPAddr, logger).Run(ctx); err != nil {
		logger.Error(err, "HTTP server failed", "addr", cfg.HTTPAddr)
		return 1
	}
	return 0
}
