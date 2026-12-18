package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/allensandiego/system-agent/internal/auth"
	"github.com/allensandiego/system-agent/internal/process"
	"github.com/allensandiego/system-agent/internal/runner"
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

type stubRunner struct {
	lastReq runner.Request
	resp    runner.Result
	err     error
}

func (r *stubRunner) Run(_ context.Context, req runner.Request) (runner.Result, error) {
	r.lastReq = req
	return r.resp, r.err
}

type stubProcessManager struct {
	lastFilter    string
	listResp      []process.Info
	listErr       error
	lastPID       int32
	lastForce     bool
	terminateResp process.TerminateResult
	terminateErr  error
}

func (m *stubProcessManager) List(_ context.Context, nameFilter string) ([]process.Info, error) {
	m.lastFilter = nameFilter
	return m.listResp, m.listErr
}

func (m *stubProcessManager) Terminate(_ context.Context, pid int32, force bool) (process.TerminateResult, error) {
	m.lastPID = pid
	m.lastForce = force
	return m.terminateResp, m.terminateErr
}

func newTestHandler(collector *stubCollector, ctrl *stubPower, cmdRunner *stubRunner, procMgr *stubProcessManager) http.Handler {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return NewHandler("/api/v1", "test-key", collector, ctrl, cmdRunner, procMgr, logger)
}

func doAuthRequest(handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, target, r)
	req.Header.Set(auth.HeaderName, "test-key")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestEndpoints(t *testing.T) {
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
	handler := newTestHandler(collector, ctrl, &stubRunner{}, &stubProcessManager{})

	// GET /api/v1/system?memoryUnit=gb
	rec := doAuthRequest(handler, http.MethodGet, "/api/v1/system?memoryUnit=gb", "")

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
	rec = doAuthRequest(handler, http.MethodPost, "/api/v1/shutdown", "")
	if rec.Code != http.StatusOK || ctrl.shutdownCalls != 1 {
		t.Fatalf("expected 200 and 1 shutdown call, got code=%d calls=%d", rec.Code, ctrl.shutdownCalls)
	}

	// POST /api/v1/reboot
	rec = doAuthRequest(handler, http.MethodPost, "/api/v1/reboot", "")
	if rec.Code != http.StatusOK || ctrl.rebootCalls != 1 {
		t.Fatalf("expected 200 and 1 reboot call, got code=%d calls=%d", rec.Code, ctrl.rebootCalls)
	}

	// Error propagation returns 500
	ctrl.err = errors.New("permission denied")
	rec = doAuthRequest(handler, http.MethodPost, "/api/v1/shutdown", "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500 on power error, got %d", rec.Code)
	}
}

func TestRunEndpoint(t *testing.T) {
	t.Run("sync 200", func(t *testing.T) {
		exitCode := 0
		cmdRunner := &stubRunner{
			resp: runner.Result{
				PID:        1234,
				Background: false,
				ExitCode:   &exitCode,
				Stdout:     "hello\n",
				DurationMs: 12,
			},
		}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, cmdRunner, &stubProcessManager{})

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/run", `{"command":"echo","args":["hello"]}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
		}
		if cmdRunner.lastReq.Command != "echo" || len(cmdRunner.lastReq.Args) != 1 || cmdRunner.lastReq.Args[0] != "hello" {
			t.Fatalf("unexpected request passed to runner: %+v", cmdRunner.lastReq)
		}

		var got runner.Result
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if got.PID != 1234 || got.Background || got.Stdout != "hello\n" || got.ExitCode == nil || *got.ExitCode != 0 {
			t.Fatalf("unexpected result: %+v", got)
		}
	})

	t.Run("background 202", func(t *testing.T) {
		cmdRunner := &stubRunner{
			resp: runner.Result{
				PID:        5678,
				Background: true,
			},
		}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, cmdRunner, &stubProcessManager{})

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/run", `{"command":"sleep","args":["10"],"background":true}`)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("expected 202, got %d (%s)", rec.Code, rec.Body.String())
		}

		var got runner.Result
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if got.PID != 5678 || !got.Background {
			t.Fatalf("unexpected background result: %+v", got)
		}
	})

	t.Run("invalid JSON 400", func(t *testing.T) {
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, &stubProcessManager{})

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/run", `{bad json`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("ErrInvalidRequest 400", func(t *testing.T) {
		cmdRunner := &stubRunner{err: runner.ErrInvalidRequest}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, cmdRunner, &stubProcessManager{})

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/run", `{}`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("ErrCommandNotAllowed 403", func(t *testing.T) {
		cmdRunner := &stubRunner{err: runner.ErrCommandNotAllowed}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, cmdRunner, &stubProcessManager{})

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/run", `{"command":"rm"}`)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403, got %d", rec.Code)
		}
	})

	t.Run("unexpected error 500", func(t *testing.T) {
		cmdRunner := &stubRunner{err: errors.New("exec boom")}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, cmdRunner, &stubProcessManager{})

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/run", `{"command":"echo"}`)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("expected 500, got %d", rec.Code)
		}
	})
}

func TestProcessesEndpoint(t *testing.T) {
	t.Run("without name filter", func(t *testing.T) {
		procMgr := &stubProcessManager{
			listResp: []process.Info{
				{PID: 10, Name: "init", Cmdline: "/sbin/init"},
				{PID: 42, Name: "agent", Cmdline: "system-agent"},
			},
		}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, procMgr)

		rec := doAuthRequest(handler, http.MethodGet, "/api/v1/processes", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if procMgr.lastFilter != "" {
			t.Fatalf("expected empty filter, got %q", procMgr.lastFilter)
		}

		var got struct {
			Processes []process.Info `json:"processes"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if len(got.Processes) != 2 || got.Processes[0].PID != 10 || got.Processes[1].Name != "agent" {
			t.Fatalf("unexpected processes response: %+v", got.Processes)
		}
	})

	t.Run("with name filter", func(t *testing.T) {
		procMgr := &stubProcessManager{
			listResp: []process.Info{
				{PID: 42, Name: "agent", Cmdline: "system-agent"},
			},
		}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, procMgr)

		rec := doAuthRequest(handler, http.MethodGet, "/api/v1/processes?name=agent", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if procMgr.lastFilter != "agent" {
			t.Fatalf("expected filter=agent, got %q", procMgr.lastFilter)
		}
	})

	t.Run("empty nil list encodes as []", func(t *testing.T) {
		procMgr := &stubProcessManager{listResp: nil}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, procMgr)

		rec := doAuthRequest(handler, http.MethodGet, "/api/v1/processes", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d", rec.Code)
		}
		if strings.TrimSpace(rec.Body.String()) != `{"processes":[]}` {
			t.Fatalf("expected {\"processes\":[]}, got %s", rec.Body.String())
		}
	})
}

func TestTerminateProcessEndpoint(t *testing.T) {
	t.Run("200 with JSON body", func(t *testing.T) {
		procMgr := &stubProcessManager{
			terminateResp: process.TerminateResult{
				PID:        999,
				Terminated: true,
				Force:      true,
			},
		}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, procMgr)

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/processes/999/terminate", `{"force":true}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
		}
		if procMgr.lastPID != 999 || !procMgr.lastForce {
			t.Fatalf("expected pid=999 force=true, got pid=%d force=%v", procMgr.lastPID, procMgr.lastForce)
		}

		var got process.TerminateResult
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal failed: %v", err)
		}
		if got.PID != 999 || !got.Terminated || !got.Force {
			t.Fatalf("unexpected terminate response: %+v", got)
		}
	})

	t.Run("200 with query param force=true and empty body", func(t *testing.T) {
		procMgr := &stubProcessManager{
			terminateResp: process.TerminateResult{
				PID:        321,
				Terminated: true,
				Force:      true,
			},
		}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, procMgr)

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/processes/321/terminate?force=true", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
		}
		if procMgr.lastPID != 321 || !procMgr.lastForce {
			t.Fatalf("expected pid=321 force=true, got pid=%d force=%v", procMgr.lastPID, procMgr.lastForce)
		}
	})

	t.Run("invalid PID 400", func(t *testing.T) {
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, &stubProcessManager{})

		for _, pid := range []string{"abc", "0", "-5"} {
			rec := doAuthRequest(handler, http.MethodPost, "/api/v1/processes/"+pid+"/terminate", "")
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("pid=%s: expected 400, got %d", pid, rec.Code)
			}
		}
	})

	t.Run("malformed JSON body 400", func(t *testing.T) {
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, &stubProcessManager{})

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/processes/123/terminate", `{invalid`)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("ErrSelfTerminate 400", func(t *testing.T) {
		procMgr := &stubProcessManager{terminateErr: process.ErrSelfTerminate}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, procMgr)

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/processes/123/terminate", "")
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d", rec.Code)
		}
	})

	t.Run("ErrNotFound 404", func(t *testing.T) {
		procMgr := &stubProcessManager{terminateErr: process.ErrNotFound}
		handler := newTestHandler(&stubCollector{}, &stubPower{}, &stubRunner{}, procMgr)

		rec := doAuthRequest(handler, http.MethodPost, "/api/v1/processes/123/terminate", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d", rec.Code)
		}
	})
}
