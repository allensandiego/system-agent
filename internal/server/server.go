package server

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/allensandiego/system-agent/internal/auth"
	"github.com/allensandiego/system-agent/internal/config"
	"github.com/allensandiego/system-agent/internal/power"
	"github.com/allensandiego/system-agent/internal/process"
	"github.com/allensandiego/system-agent/internal/runner"
	"github.com/allensandiego/system-agent/internal/system"
)

const maxRequestBodyBytes = 1 << 20

// NewHandler constructs the authenticated HTTP handler for system-agent.
func NewHandler(contextPath, apiKey string, collector system.Collector, ctrl power.Controller, cmdRunner runner.Runner, procMgr process.Manager, logger *slog.Logger) http.Handler {
	return NewHandlerWithApps(contextPath, apiKey, collector, ctrl, cmdRunner, procMgr, nil, logger)
}

// NewHandlerWithApps constructs the authenticated HTTP handler with server-configured apps.
func NewHandlerWithApps(contextPath, apiKey string, collector system.Collector, ctrl power.Controller, cmdRunner runner.Runner, procMgr process.Manager, apps map[string]config.AppConfig, logger *slog.Logger) http.Handler {
	store := newAppStore(apps)
	mux := buildAPIMux(contextPath, collector, ctrl, cmdRunner, procMgr, store, logger)
	return auth.Middleware(apiKey, mux)
}

// NewHandlerWithConfig constructs the HTTP handler with Web UI and live config management.
func NewHandlerWithConfig(cfg config.Config, apiKey string, collector system.Collector, ctrl power.Controller, cmdRunner *runner.OSRunner, procMgr *process.OSManager, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	store := newAppStore(cfg.Apps)
	mux := buildAPIMux(cfg.ContextPath, collector, ctrl, cmdRunner, procMgr, store, logger)
	registerConfigRoutes(mux, cfg, store, cmdRunner, procMgr, logger)

	root := http.NewServeMux()
	registerUIRoutes(root, cfg.ContextPath)
	root.Handle("/", auth.Middleware(apiKey, mux))
	return root
}

func buildAPIMux(contextPath string, collector system.Collector, ctrl power.Controller, cmdRunner runner.Runner, procMgr process.Manager, store *appStore, logger *slog.Logger) *http.ServeMux {
	if logger == nil {
		logger = slog.Default()
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET "+contextPath+"/system", func(w http.ResponseWriter, r *http.Request) {
		unit := r.URL.Query().Get("memoryUnit")
		data, err := collector.Collect(r.Context(), unit)
		if err != nil {
			logger.Error("failed to collect system metrics", "err", err)
			http.Error(w, "failed to collect system metrics", http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, data, logger)
	})

	handlePower := func(action string, fn func() error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if err := fn(); err != nil {
				logger.Error("power command failed", "action", action, "err", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusOK)
		}
	}

	mux.HandleFunc("POST "+contextPath+"/shutdown", handlePower("shutdown", ctrl.Shutdown))
	mux.HandleFunc("POST "+contextPath+"/reboot", handlePower("reboot", ctrl.Reboot))

	mux.HandleFunc("POST "+contextPath+"/run", func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		}
		var req runner.Request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			writeJSONError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		res, err := cmdRunner.Run(r.Context(), req)
		if err != nil {
			switch {
			case errors.Is(err, runner.ErrInvalidRequest):
				writeJSONError(w, http.StatusBadRequest, err.Error())
			case errors.Is(err, runner.ErrCommandNotAllowed):
				writeJSONError(w, http.StatusForbidden, err.Error())
			default:
				logger.Error("failed to run command", "err", err)
				writeJSONError(w, http.StatusInternalServerError, "failed to execute command")
			}
			return
		}

		status := http.StatusOK
		if res.Background {
			status = http.StatusAccepted
		}
		writeJSON(w, status, res, logger)
	})

	mux.HandleFunc("GET "+contextPath+"/processes", func(w http.ResponseWriter, r *http.Request) {
		name := r.URL.Query().Get("name")
		procs, err := procMgr.List(r.Context(), name)
		if err != nil {
			logger.Error("failed to list processes", "err", err)
			writeJSONError(w, http.StatusInternalServerError, "failed to list processes")
			return
		}
		if procs == nil {
			procs = []process.Info{}
		}
		writeJSON(w, http.StatusOK, map[string][]process.Info{"processes": procs}, logger)
	})

	mux.HandleFunc("POST "+contextPath+"/processes/{pid}/terminate", func(w http.ResponseWriter, r *http.Request) {
		pid, err := strconv.ParseInt(r.PathValue("pid"), 10, 32)
		if err != nil || pid <= 0 {
			writeJSONError(w, http.StatusBadRequest, "invalid pid: must be a positive integer")
			return
		}

		var body struct {
			Force bool `json:"force"`
		}
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
				var maxBytesErr *http.MaxBytesError
				if errors.As(err, &maxBytesErr) {
					writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
					return
				}
				writeJSONError(w, http.StatusBadRequest, "invalid JSON request body")
				return
			}
		}

		force := body.Force || strings.EqualFold(r.URL.Query().Get("force"), "true")
		res, err := procMgr.Terminate(r.Context(), int32(pid), force)
		if err != nil {
			switch {
			case errors.Is(err, process.ErrInvalidPID), errors.Is(err, process.ErrSelfTerminate):
				writeJSONError(w, http.StatusBadRequest, err.Error())
			case errors.Is(err, process.ErrNotFound):
				writeJSONError(w, http.StatusNotFound, err.Error())
			case errors.Is(err, process.ErrProcessNotAllowed):
				writeJSONError(w, http.StatusForbidden, err.Error())
			default:
				logger.Error("failed to terminate process", "pid", pid, "err", err)
				writeJSONError(w, http.StatusInternalServerError, "failed to terminate process")
			}
			return
		}

		writeJSON(w, http.StatusOK, res, logger)
	})

	registerAppRoutes(mux, contextPath, store, cmdRunner, procMgr, logger)

	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any, logger *slog.Logger) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil && logger != nil {
		logger.Error("failed to encode JSON response", "err", err)
	}
}

func writeJSONError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg}, nil)
}
