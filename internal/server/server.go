package server

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/allensandiego/system-agent/internal/auth"
	"github.com/allensandiego/system-agent/internal/power"
	"github.com/allensandiego/system-agent/internal/system"
)

// NewHandler constructs the authenticated HTTP handler for system-agent.
func NewHandler(contextPath, apiKey string, collector system.Collector, ctrl power.Controller, logger *slog.Logger) http.Handler {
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
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(data); err != nil {
			logger.Error("failed to encode system metrics", "err", err)
		}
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

	return auth.Middleware(apiKey, mux)
}
