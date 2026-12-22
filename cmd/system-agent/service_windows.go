//go:build windows

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows/svc"
)

const windowsServiceName = "SystemAgent"

func prepareServiceEnvironment() (io.Writer, func(), error) {
	isSvc, err := svc.IsWindowsService()
	if err != nil || !isSvc {
		return os.Stderr, func() {}, nil
	}

	exePath, err := os.Executable()
	if err == nil {
		_ = os.Chdir(filepath.Dir(exePath))
	}

	logPath := "system-agent.log"
	if exePath != "" {
		logPath = filepath.Join(filepath.Dir(exePath), "system-agent.log")
	}
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return os.Stderr, func() {}, nil
	}
	return f, func() { _ = f.Close() }, nil
}

func runWithLifecycle(logger *slog.Logger, run func(ctx context.Context, onReady func()) error) error {
	isSvc, err := svc.IsWindowsService()
	if err != nil {
		return fmt.Errorf("detect windows service: %w", err)
	}
	if !isSvc {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return run(ctx, func() {})
	}

	return svc.Run(windowsServiceName, &windowsServiceHandler{
		logger: logger,
		run:    run,
	})
}

type windowsServiceHandler struct {
	logger *slog.Logger
	run    func(ctx context.Context, onReady func()) error
}

func (h *windowsServiceHandler) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const accepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	readyCh := make(chan struct{})
	doneCh := make(chan error, 1)

	go func() {
		doneCh <- h.run(ctx, func() {
			close(readyCh)
		})
	}()

	select {
	case <-readyCh:
		changes <- svc.Status{State: svc.Running, Accepts: accepted}
	case err := <-doneCh:
		if err != nil {
			h.logger.Error("service failed to start", "err", err)
			return false, 1
		}
		return false, 0
	}

	for {
		select {
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				changes <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				if err := <-doneCh; err != nil {
					h.logger.Error("service stopped with error", "err", err)
					return false, 1
				}
				return false, 0
			}
		case err := <-doneCh:
			if err != nil {
				h.logger.Error("service exited with error", "err", err)
				return false, 1
			}
			return false, 0
		}
	}
}
