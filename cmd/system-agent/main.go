package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/allensandiego/system-agent/internal/auth"
	"github.com/allensandiego/system-agent/internal/config"
	"github.com/allensandiego/system-agent/internal/power"
	"github.com/allensandiego/system-agent/internal/process"
	"github.com/allensandiego/system-agent/internal/runner"
	"github.com/allensandiego/system-agent/internal/server"
	"github.com/allensandiego/system-agent/internal/system"
)

func main() {
	logOut, closeLog, err := prepareServiceEnvironment()
	if err != nil {
		os.Exit(1)
	}
	defer closeLog()

	logger := slog.New(slog.NewTextHandler(logOut, nil))

	cfg, err := config.Load(os.Args[1:])
	if err != nil {
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(0)
		}
		logger.Error("failed to load configuration", "err", err)
		os.Exit(1)
	}

	apiKey, err := auth.LoadOrCreateKey(cfg.KeyFile)
	if err != nil {
		logger.Error("failed to load or create API key", "path", cfg.KeyFile, "err", err)
		os.Exit(1)
	}

	cmdRunner := &runner.OSRunner{AllowedCommands: cfg.EffectiveAllowedCommands()}
	procMgr := &process.OSManager{AllowedPatterns: cfg.EffectiveProcessPatterns()}

	handler := server.NewHandlerWithConfig(
		cfg,
		apiKey,
		system.GopsutilCollector{},
		power.OSController{},
		cmdRunner,
		procMgr,
		logger,
	)

	srv := &http.Server{
		Addr:              cfg.Address(),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	err = runWithLifecycle(logger, func(ctx context.Context, onReady func()) error {
		ln, err := net.Listen("tcp", cfg.Address())
		if err != nil {
			return err
		}

		logger.Info("starting system-agent", "addr", cfg.Address(), "contextPath", cfg.ContextPath)
		onReady()

		errCh := make(chan error, 1)
		go func() {
			if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errCh <- err
			}
			close(errCh)
		}()

		select {
		case err := <-errCh:
			return err
		case <-ctx.Done():
			logger.Info("shutting down system-agent")
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return srv.Shutdown(shutdownCtx)
		}
	})
	if err != nil {
		logger.Error("server error", "err", err)
		os.Exit(1)
	}
}
