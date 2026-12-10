package auth

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateKey(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "authorizedKey.txt")

	created, err := LoadOrCreateKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateKey create failed: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(created)
	if err != nil || len(raw) != 32 {
		t.Fatalf("expected 32-byte base64 key, got len=%d err=%v", len(raw), err)
	}

	reloaded, err := LoadOrCreateKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateKey reload failed: %v", err)
	}
	if reloaded != created {
		t.Fatalf("expected reloaded key %q to match created %q", reloaded, created)
	}
}

func TestMiddlewareBlocksUnauthorized(t *testing.T) {
	called := false
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	})
	handler := Middleware("secret-key", next)

	for _, key := range []string{"", "wrong-key"} {
		called = false
		req := httptest.NewRequest(http.MethodGet, "/api/v1/system", nil)
		if key != "" {
			req.Header.Set(HeaderName, key)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("key=%q: expected 401, got %d", key, rec.Code)
		}
		if called {
			t.Fatalf("key=%q: next handler should not be called on 401", key)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/system", nil)
	req.Header.Set(HeaderName, "secret-key")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !called {
		t.Fatalf("expected 200 and next called, got code=%d called=%v", rec.Code, called)
	}
}
