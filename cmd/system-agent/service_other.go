//go:build !windows

package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

func prepareServiceEnvironment() (io.Writer, func(), error) {
	return os.Stderr, func() {}, nil
}

func runWithLifecycle(_ *slog.Logger, run func(ctx context.Context, onReady func()) error) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return run(ctx, func() {})
}
