package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/allensandiego/system-agent/internal/auth"
	"github.com/allensandiego/system-agent/internal/config"
	"github.com/allensandiego/system-agent/internal/power"
	"github.com/allensandiego/system-agent/internal/process"
	"github.com/allensandiego/system-agent/internal/runner"
)

func TestWebUIAndLiveConfigReload(t *testing.T) {
	dir := t.TempDir()
	propsPath := filepath.Join(dir, "application.properties")
	cfg := config.Config{
		Host:        config.DefaultHost,
		Port:        config.DefaultPort,
		ContextPath: "/api/v1",
		ConfigFile:  propsPath,
	}

	cmdRunner := &runner.OSRunner{}
	procMgr := &process.OSManager{}
	h := NewHandlerWithConfig(cfg, "secret-key", nil, power.OSController{}, cmdRunner, procMgr, nil)

	// Web UI should be served without X-API-KEY header at /ui and /.
	for _, path := range []string{"/ui", "/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s expected 200, got %d", path, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), `const API_BASE = "/api/v1";`) {
			t.Fatalf("GET %s did not inject API_BASE", path)
		}
	}

	// API config endpoint requires X-API-KEY.
	unauthReq := httptest.NewRequest(http.MethodGet, "/api/v1/config", nil)
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/v1/config without key expected 401, got %d", unauthRec.Code)
	}

	// PUT /api/v1/config updates properties file, runner allowlist, and process patterns live.
	body := `{
		"allowedCommands": ["notepad.exe"],
		"apps": {
			"basalt_qwen4": {
				"id": "basalt_qwen4",
				"name": "Basalt Qwen4",
				"command": "C:\\Users\\Allen\\Desktop\\Start-Basalt Qwen4.ps1",
				"match": "Qwen4.basalt"
			}
		}
	}`
	putReq := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewBufferString(body))
	putReq.Header.Set(auth.HeaderName, "secret-key")
	putRec := httptest.NewRecorder()
	h.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/v1/config expected 200, got %d: %s", putRec.Code, putRec.Body.String())
	}

	var got configPayload
	if err := json.NewDecoder(putRec.Body).Decode(&got); err != nil {
		t.Fatalf("decode PUT response: %v", err)
	}
	if len(got.Apps) != 1 || got.Apps["basalt_qwen4"].Name != "Basalt Qwen4" {
		t.Fatalf("unexpected apps in PUT response: %+v", got.Apps)
	}

	// Verify persisted to application.properties.
	reloaded, err := config.Load([]string{"--config", propsPath})
	if err != nil {
		t.Fatalf("config.Load after PUT failed: %v", err)
	}
	if len(reloaded.AllowedCommands) != 1 || reloaded.AllowedCommands[0] != "notepad.exe" {
		t.Fatalf("unexpected persisted AllowedCommands: %v", reloaded.AllowedCommands)
	}
	if reloaded.Apps["basalt_qwen4"].Command != `C:\Users\Allen\Desktop\Start-Basalt Qwen4.ps1` {
		t.Fatalf("unexpected persisted app command: %+v", reloaded.Apps["basalt_qwen4"])
	}

	// Verify runner and process manager were updated in-memory.
	if len(cmdRunner.AllowedCommands) != 2 {
		t.Fatalf("expected runner AllowedCommands to have 2 entries, got %v", cmdRunner.AllowedCommands)
	}
	if len(procMgr.AllowedPatterns) != 3 {
		t.Fatalf("expected procMgr AllowedPatterns to have 3 entries, got %v", procMgr.AllowedPatterns)
	}
}
