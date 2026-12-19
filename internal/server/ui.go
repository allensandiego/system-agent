package server

import (
	_ "embed"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/allensandiego/system-agent/internal/config"
	"github.com/allensandiego/system-agent/internal/process"
	"github.com/allensandiego/system-agent/internal/runner"
)

//go:embed ui.html
var uiHTML string

type configPayload struct {
	ConfigFile      string                      `json:"configFile,omitempty"`
	AllowedCommands []string                    `json:"allowedCommands"`
	Apps            map[string]config.AppConfig `json:"apps"`
}

func registerUIRoutes(root *http.ServeMux, contextPath string) {
	rendered := []byte(strings.ReplaceAll(uiHTML, "__CONTEXT_PATH__", contextPath))
	serveUI := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(rendered)
	}
	root.HandleFunc("GET /{$}", serveUI)
	root.HandleFunc("GET /ui", serveUI)
}

func registerConfigRoutes(
	mux *http.ServeMux,
	cfg config.Config,
	store *appStore,
	cmdRunner *runner.OSRunner,
	procMgr *process.OSManager,
	logger *slog.Logger,
) {
	var mu sync.Mutex
	current := cfg

	mux.HandleFunc("GET "+cfg.ContextPath+"/config", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		allowed := append([]string(nil), current.AllowedCommands...)
		configFile := current.ConfigFile
		mu.Unlock()

		if allowed == nil {
			allowed = []string{}
		}
		writeJSON(w, http.StatusOK, configPayload{
			ConfigFile:      configFile,
			AllowedCommands: allowed,
			Apps:            store.snapshot(),
		}, logger)
	})

	mux.HandleFunc("PUT "+cfg.ContextPath+"/config", func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBodyBytes)
		}
		var req configPayload
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			var maxBytesErr *http.MaxBytesError
			if errors.As(err, &maxBytesErr) {
				writeJSONError(w, http.StatusRequestEntityTooLarge, "request body too large")
				return
			}
			writeJSONError(w, http.StatusBadRequest, "invalid JSON request body")
			return
		}

		allowed := cleanStringList(req.AllowedCommands)
		apps, err := normalizeApps(req.Apps)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}

		mu.Lock()
		defer mu.Unlock()

		next := current
		next.AllowedCommands = allowed
		next.Apps = apps

		if next.ConfigFile != "" {
			if err := config.SaveProperties(next.ConfigFile, next); err != nil {
				logger.Error("failed to save config properties", "path", next.ConfigFile, "err", err)
				writeJSONError(w, http.StatusInternalServerError, "failed to save configuration file")
				return
			}
		}

		current = next
		store.replace(apps)
		if cmdRunner != nil {
			cmdRunner.SetAllowedCommands(next.EffectiveAllowedCommands())
		}
		if procMgr != nil {
			procMgr.SetAllowedPatterns(next.EffectiveProcessPatterns())
		}

		respAllowed := append([]string(nil), allowed...)
		if respAllowed == nil {
			respAllowed = []string{}
		}
		writeJSON(w, http.StatusOK, configPayload{
			ConfigFile:      next.ConfigFile,
			AllowedCommands: respAllowed,
			Apps:            store.snapshot(),
		}, logger)
	})
}

func cleanStringList(items []string) []string {
	var out []string
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}

func normalizeApps(in map[string]config.AppConfig) (map[string]config.AppConfig, error) {
	out := make(map[string]config.AppConfig, len(in))
	for rawID, app := range in {
		id := strings.TrimSpace(rawID)
		if id == "" {
			id = strings.TrimSpace(app.ID)
		}
		if id == "" || strings.ContainsAny(id, " \t\r\n.") {
			return nil, errors.New("app id must be non-empty and cannot contain spaces or dots")
		}
		cmd := strings.TrimSpace(app.Command)
		if cmd == "" {
			return nil, errors.New("app command is required for " + id)
		}
		app.ID = id
		app.Name = strings.TrimSpace(app.Name)
		if app.Name == "" {
			app.Name = id
		}
		app.Command = cmd
		app.Args = cleanStringList(app.Args)
		app.WorkingDir = strings.TrimSpace(app.WorkingDir)
		app.Match = strings.TrimSpace(app.Match)
		out[id] = app
	}
	return out, nil
}
