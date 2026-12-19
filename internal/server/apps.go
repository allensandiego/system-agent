package server

import (
	"cmp"
	"context"
	"log/slog"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/allensandiego/system-agent/internal/config"
	"github.com/allensandiego/system-agent/internal/process"
	"github.com/allensandiego/system-agent/internal/runner"
)

type appStore struct {
	mu   sync.RWMutex
	apps map[string]config.AppConfig
}

func newAppStore(initial map[string]config.AppConfig) *appStore {
	cloned := make(map[string]config.AppConfig, len(initial))
	maps.Copy(cloned, initial)
	return &appStore{apps: cloned}
}

func (s *appStore) list() []config.AppConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]config.AppConfig, 0, len(s.apps))
	for _, app := range s.apps {
		out = append(out, app)
	}
	return out
}

func (s *appStore) snapshot() map[string]config.AppConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cloned := make(map[string]config.AppConfig, len(s.apps))
	maps.Copy(cloned, s.apps)
	return cloned
}

func (s *appStore) get(id string) (config.AppConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	app, ok := s.apps[id]
	return app, ok
}

func (s *appStore) replace(next map[string]config.AppConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cloned := make(map[string]config.AppConfig, len(next))
	maps.Copy(cloned, next)
	s.apps = cloned
}

type appStatus struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Running bool    `json:"running"`
	PIDs    []int32 `json:"pids"`
}

func registerAppRoutes(mux *http.ServeMux, contextPath string, store *appStore, cmdRunner runner.Runner, procMgr process.Manager, logger *slog.Logger) {
	mux.HandleFunc("GET "+contextPath+"/apps", func(w http.ResponseWriter, r *http.Request) {
		procs, err := procMgr.List(r.Context(), "")
		if err != nil {
			logger.Error("failed to list processes for apps", "err", err)
			writeJSONError(w, http.StatusInternalServerError, "failed to inspect running apps")
			return
		}

		apps := store.list()
		statuses := make([]appStatus, 0, len(apps))
		for _, app := range apps {
			statuses = append(statuses, buildAppStatus(app, procs))
		}
		slices.SortFunc(statuses, func(a, b appStatus) int {
			return cmp.Compare(a.ID, b.ID)
		})
		writeJSON(w, http.StatusOK, map[string][]appStatus{"apps": statuses}, logger)
	})

	mux.HandleFunc("GET "+contextPath+"/apps/{id}", func(w http.ResponseWriter, r *http.Request) {
		app, ok := store.get(r.PathValue("id"))
		if !ok {
			writeJSONError(w, http.StatusNotFound, "app not found")
			return
		}
		procs, err := procMgr.List(r.Context(), "")
		if err != nil {
			logger.Error("failed to list processes for app", "app", app.ID, "err", err)
			writeJSONError(w, http.StatusInternalServerError, "failed to inspect running app")
			return
		}
		writeJSON(w, http.StatusOK, buildAppStatus(app, procs), logger)
	})

	mux.HandleFunc("POST "+contextPath+"/apps/{id}/start", func(w http.ResponseWriter, r *http.Request) {
		app, ok := store.get(r.PathValue("id"))
		if !ok {
			writeJSONError(w, http.StatusNotFound, "app not found")
			return
		}
		if strings.TrimSpace(app.Command) == "" {
			writeJSONError(w, http.StatusBadRequest, "app command is not configured")
			return
		}

		workDir := app.WorkingDir
		if workDir == "" && filepath.IsAbs(app.Command) {
			workDir = filepath.Dir(app.Command)
		}

		res, err := cmdRunner.Run(r.Context(), runner.Request{
			Command:    app.Command,
			Args:       app.Args,
			WorkingDir: workDir,
			Background: true,
		})
		if err != nil {
			logger.Error("failed to start app", "app", app.ID, "err", err)
			writeJSONError(w, http.StatusInternalServerError, "failed to start app")
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"id":      app.ID,
			"started": true,
			"pid":     res.PID,
		}, logger)
	})

	mux.HandleFunc("POST "+contextPath+"/apps/{id}/stop", func(w http.ResponseWriter, r *http.Request) {
		app, ok := store.get(r.PathValue("id"))
		if !ok {
			writeJSONError(w, http.StatusNotFound, "app not found")
			return
		}
		stopped, err := stopMatchingApp(r.Context(), app, procMgr)
		if err != nil {
			logger.Error("failed to stop app", "app", app.ID, "err", err)
			writeJSONError(w, http.StatusInternalServerError, "failed to stop app")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"id":          app.ID,
			"stopped":     true,
			"stoppedPids": stopped,
		}, logger)
	})
}

func stopMatchingApp(ctx context.Context, app config.AppConfig, procMgr process.Manager) ([]int32, error) {
	procs, err := procMgr.List(ctx, "")
	if err != nil {
		return nil, err
	}
	status := buildAppStatus(app, procs)
	stopped := make([]int32, 0, len(status.PIDs))
	for _, pid := range status.PIDs {
		if _, err := procMgr.Terminate(ctx, pid, true); err == nil {
			stopped = append(stopped, pid)
		}
	}
	return stopped, nil
}

func buildAppStatus(app config.AppConfig, procs []process.Info) appStatus {
	name := app.Name
	if name == "" {
		name = app.ID
	}

	needle := strings.TrimSpace(app.Match)
	if needle == "" {
		needle = filepath.Base(app.Command)
	}
	needleLower := strings.ToLower(needle)

	pids := make([]int32, 0)
	if needleLower != "" {
		for _, p := range procs {
			if strings.Contains(strings.ToLower(p.Name), needleLower) ||
				strings.Contains(strings.ToLower(p.Cmdline), needleLower) {
				pids = append(pids, p.PID)
			}
		}
	}

	return appStatus{
		ID:      app.ID,
		Name:    name,
		Running: len(pids) > 0,
		PIDs:    pids,
	}
}
