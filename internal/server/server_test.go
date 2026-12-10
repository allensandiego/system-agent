package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/allensandiego/system-agent/internal/auth"
	"github.com/allensandiego/system-agent/internal/system"
)

type stubCollector struct {
	lastUnit string
	resp     system.System
	err      error
}

func (s *stubCollector) Collect(_ context.Context, memoryUnit string) (system.System, error) {
	s.lastUnit = memoryUnit
	return s.resp, s.err
}

type stubPower struct {
	shutdownCalls int
	rebootCalls   int
	err           error
}

func (p *stubPower) Shutdown() error {
	p.shutdownCalls++
	return p.err
}

func (p *stubPower) Reboot() error {
	p.rebootCalls++
	return p.err
}

func TestEndpoints(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	collector := &stubCollector{
		resp: system.System{
			Processor: system.Processor{
				Name:    "Test CPU",
				Family:  "6",
				Model:   "158",
				Vendor:  "GenuineIntel",
				CpuLoad: 25.5,
				Temp:    48.0,
			},
			Memory: system.Memory{
				Available: 8.0,
				Total:     16.0,
				Used:      8.0,
			},
		},
	}
	ctrl := &stubPower{}
	handler := NewHandler("/api/v1", "test-key", collector, ctrl, logger)

	// GET /api/v1/system?memoryUnit=gb
	req := httptest.NewRequest(http.MethodGet, "/api/v1/system?memoryUnit=gb", nil)
	req.Header.Set(auth.HeaderName, "test-key")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	if collector.lastUnit != "gb" {
		t.Fatalf("expected memoryUnit=gb, got %q", collector.lastUnit)
	}
	var got system.System
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("unmarshal failed: %v", err)
	}
	if got.Processor.Name != "Test CPU" || got.Memory.Total != 16.0 {
		t.Fatalf("unexpected response payload: %+v", got)
	}

	// POST /api/v1/shutdown
	req = httptest.NewRequest(http.MethodPost, "/api/v1/shutdown", nil)
	req.Header.Set(auth.HeaderName, "test-key")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || ctrl.shutdownCalls != 1 {
		t.Fatalf("expected 200 and 1 shutdown call, got code=%d calls=%d", rec.Code, ctrl.shutdownCalls)
	}

	// POST /api/v1/reboot
	req = httptest.NewRequest(http.MethodPost, "/api/v1/reboot", nil)
	req.Header.Set(auth.HeaderName, "test-key")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || ctrl.rebootCalls != 1 {
		t.Fatalf("expected 200 and 1 reboot call, got code=%d calls=%d", rec.Code, ctrl.rebootCalls)
	}

	// Error propagation returns 500
	ctrl.err = errors.New("permission denied")
	req = httptest.NewRequest(http.MethodPost, "/api/v1/shutdown", nil)
	req.Header.Set(auth.HeaderName, "test-key")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on power error, got %d", rec.Code)
	}
}
