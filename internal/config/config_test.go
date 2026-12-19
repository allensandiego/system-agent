package config

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestLoadDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg, err := Load([]string{"--config", filepath.Join(dir, "missing.properties")})
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if cfg.Port != DefaultPort {
		t.Fatalf("expected default port %d, got %d", DefaultPort, cfg.Port)
	}
	if cfg.ContextPath != DefaultContextPath {
		t.Fatalf("expected context path %q, got %q", DefaultContextPath, cfg.ContextPath)
	}
	if len(cfg.AllowedCommands) != 0 {
		t.Fatalf("expected empty AllowedCommands by default, got %v", cfg.AllowedCommands)
	}
}

func TestLoadPrecedence(t *testing.T) {
	dir := t.TempDir()
	propsPath := filepath.Join(dir, "application.properties")
	props := "server.port=8080\nserver.servlet.context-path=/custom/\n"
	if err := os.WriteFile(propsPath, []byte(props), 0o600); err != nil {
		t.Fatal(err)
	}

	// Properties file overrides default.
	cfg, err := Load([]string{"--config", propsPath})
	if err != nil {
		t.Fatalf("Load properties failed: %v", err)
	}
	if cfg.Port != 8080 {
		t.Fatalf("expected port 8080 from properties, got %d", cfg.Port)
	}
	if cfg.ContextPath != "/custom" {
		t.Fatalf("expected normalized context path /custom, got %q", cfg.ContextPath)
	}

	// Env overrides properties file.
	t.Setenv("SERVER_PORT", "9090")
	cfg, err = Load([]string{"--config", propsPath})
	if err != nil {
		t.Fatalf("Load env failed: %v", err)
	}
	if cfg.Port != 9090 {
		t.Fatalf("expected port 9090 from env, got %d", cfg.Port)
	}

	// CLI flag overrides env and properties file.
	cfg, err = Load([]string{"--config", propsPath, "--port", "9999"})
	if err != nil {
		t.Fatalf("Load flag failed: %v", err)
	}
	if cfg.Port != 9999 {
		t.Fatalf("expected port 9999 from flag, got %d", cfg.Port)
	}
}

func TestLoadInvalidPort(t *testing.T) {
	dir := t.TempDir()
	if _, err := Load([]string{"--config", filepath.Join(dir, "none"), "--port", "70000"}); err == nil {
		t.Fatal("expected error for out-of-range port")
	}
}

func TestLoadAllowedCommandsPrecedence(t *testing.T) {
	dir := t.TempDir()
	propsPath := filepath.Join(dir, "application.properties")
	props := "agent.allowed-commands= ls , , echo , /usr/bin/git \n"
	if err := os.WriteFile(propsPath, []byte(props), 0o600); err != nil {
		t.Fatal(err)
	}

	// Properties file overrides default.
	cfg, err := Load([]string{"--config", propsPath})
	if err != nil {
		t.Fatalf("Load properties failed: %v", err)
	}
	wantProps := []string{"ls", "echo", "/usr/bin/git"}
	if !reflect.DeepEqual(cfg.AllowedCommands, wantProps) {
		t.Fatalf("expected AllowedCommands %v from properties, got %v", wantProps, cfg.AllowedCommands)
	}

	// Env overrides properties file.
	t.Setenv("AGENT_ALLOWED_COMMANDS", " cat , , grep ")
	cfg, err = Load([]string{"--config", propsPath})
	if err != nil {
		t.Fatalf("Load env failed: %v", err)
	}
	wantEnv := []string{"cat", "grep"}
	if !reflect.DeepEqual(cfg.AllowedCommands, wantEnv) {
		t.Fatalf("expected AllowedCommands %v from env, got %v", wantEnv, cfg.AllowedCommands)
	}

	// CLI flag overrides env and properties file.
	cfg, err = Load([]string{"--config", propsPath, "--allowed-commands", " pwd , , whoami "})
	if err != nil {
		t.Fatalf("Load flag failed: %v", err)
	}
	wantFlag := []string{"pwd", "whoami"}
	if !reflect.DeepEqual(cfg.AllowedCommands, wantFlag) {
		t.Fatalf("expected AllowedCommands %v from flag, got %v", wantFlag, cfg.AllowedCommands)
	}

	// Explicit empty CLI flag clears env/properties.
	cfg, err = Load([]string{"--config", propsPath, "--allowed-commands", " , "})
	if err != nil {
		t.Fatalf("Load empty flag failed: %v", err)
	}
	if len(cfg.AllowedCommands) != 0 {
		t.Fatalf("expected empty AllowedCommands when flag cleared, got %v", cfg.AllowedCommands)
	}
}

func TestSavePropertiesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	propsPath := filepath.Join(dir, "application.properties")

	orig := Config{
		Host:            DefaultHost,
		Port:            8765,
		ContextPath:     "/api/v1",
		AllowedCommands: []string{`C:\Tools\tool.exe`, "notepad.exe"},
		Apps: map[string]AppConfig{
			"basalt": {
				ID:      "basalt",
				Name:    "Basalt Qwen4",
				Command: `C:\Users\Allen\Desktop\Start-Basalt Qwen4.ps1`,
				Match:   "Qwen4.basalt",
			},
		},
	}

	if err := SaveProperties(propsPath, orig); err != nil {
		t.Fatalf("SaveProperties failed: %v", err)
	}

	loaded, err := Load([]string{"--config", propsPath})
	if err != nil {
		t.Fatalf("Load after SaveProperties failed: %v", err)
	}
	if !reflect.DeepEqual(loaded.AllowedCommands, orig.AllowedCommands) {
		t.Fatalf("AllowedCommands mismatch: got %v, want %v", loaded.AllowedCommands, orig.AllowedCommands)
	}
	if !reflect.DeepEqual(loaded.Apps, orig.Apps) {
		t.Fatalf("Apps mismatch: got %v, want %v", loaded.Apps, orig.Apps)
	}
}
