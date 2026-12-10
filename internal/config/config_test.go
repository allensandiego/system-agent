package config

import (
	"os"
	"path/filepath"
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
