package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/go-logr/zapr"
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

	if err := newRootCommand(logger).Execute(); err != nil {
		if !errors.Is(err, errExecutionFailed) {
			// Cobra can include raw arguments in validation errors.
			logger.Error(errInvalidCommand, "invalid command")
		}
		return 1
	}
	return 0
}
