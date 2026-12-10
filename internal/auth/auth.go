package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
)

const HeaderName = "X-API-KEY"

// LoadOrCreateKey reads the API key from path, or generates and persists a new
// 256-bit Base64 key with 0600 permissions if the file does not exist.
func LoadOrCreateKey(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		key := strings.TrimSpace(string(data))
		if key == "" {
			return "", fmt.Errorf("authorized key file %s is empty", path)
		}
		return key, nil
	}
	if !os.IsNotExist(err) {
		return "", fmt.Errorf("read authorized key file %s: %w", path, err)
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate random key: %w", err)
	}
	key := base64.StdEncoding.EncodeToString(raw)

	if err := os.WriteFile(path, []byte(key), 0o600); err != nil {
		return "", fmt.Errorf("write authorized key file %s: %w", path, err)
	}
	return key, nil
}

// Middleware enforces X-API-KEY header authentication using constant-time comparison.
func Middleware(expectedKey string, next http.Handler) http.Handler {
	expectedBytes := []byte(expectedKey)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		provided := r.Header.Get(HeaderName)
		if provided == "" || subtle.ConstantTimeCompare([]byte(provided), expectedBytes) != 1 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"error": "Invalid authorization key.",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}
