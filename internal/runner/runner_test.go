package runner

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestOSRunnerSyncCommandAndJSONExitCodeZero(t *testing.T) {
	dir := t.TempDir()
	r := &OSRunner{}

	res, err := r.Run(context.Background(), Request{
		Command:    "sh",
		Args:       []string{"-c", "pwd; printf '%s' \"$AGENT_TEST_VAR\"; printf 'err-msg' >&2"},
		WorkingDir: dir,
		Env:        map[string]string{"AGENT_TEST_VAR": "hello-env"},
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if res.PID <= 0 {
		t.Fatalf("expected positive PID, got %d", res.PID)
	}
	if res.Background {
		t.Fatal("expected Background=false")
	}
	if res.ExitCode == nil || *res.ExitCode != 0 {
		t.Fatalf("expected ExitCode 0, got %v", res.ExitCode)
	}
	if !strings.Contains(res.Stdout, "hello-env") {
		t.Fatalf("expected stdout to contain env value, got %q", res.Stdout)
	}
	// Resolve symlinks on macOS (/var -> /private/var) for pwd check.
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		resolvedDir = dir
	}
	if !strings.Contains(res.Stdout, resolvedDir) {
		t.Fatalf("expected stdout to contain workingDir %q, got %q", resolvedDir, res.Stdout)
	}
	if res.Stderr != "err-msg" {
		t.Fatalf("expected stderr %q, got %q", "err-msg", res.Stderr)
	}

	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if !strings.Contains(string(raw), `"exitCode":0`) {
		t.Fatalf("expected JSON to include exitCode:0, got %s", raw)
	}
}

func TestOSRunnerNonZeroExitCode(t *testing.T) {
	r := &OSRunner{}
	res, err := r.Run(context.Background(), Request{
		Script: "echo partial-out; echo fail-err >&2; exit 42",
	})
	if err != nil {
		t.Fatalf("expected nil error for non-zero exit, got %v", err)
	}
	if res.ExitCode == nil || *res.ExitCode != 42 {
		t.Fatalf("expected ExitCode 42, got %v", res.ExitCode)
	}
	if strings.TrimSpace(res.Stdout) != "partial-out" {
		t.Fatalf("expected stdout %q, got %q", "partial-out", res.Stdout)
	}
	if strings.TrimSpace(res.Stderr) != "fail-err" {
		t.Fatalf("expected stderr %q, got %q", "fail-err", res.Stderr)
	}
	if res.TimedOut {
		t.Fatal("expected TimedOut=false")
	}
}

func TestOSRunnerInlineScriptWithShell(t *testing.T) {
	r := &OSRunner{}
	res, err := r.Run(context.Background(), Request{
		Script: "printf 'from-sh'",
		Shell:  "sh",
	})
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if res.ExitCode == nil || *res.ExitCode != 0 {
		t.Fatalf("expected ExitCode 0, got %v", res.ExitCode)
	}
	if res.Stdout != "from-sh" {
		t.Fatalf("expected stdout %q, got %q", "from-sh", res.Stdout)
	}
}

func TestOSRunnerBackground(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "done.txt")
	r := &OSRunner{}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	res, err := r.Run(ctx, Request{
		Script:     "sleep 0.1; printf 'ok' > " + marker,
		Background: true,
	})
	if err != nil {
		t.Fatalf("Run background failed: %v", err)
	}
	// Cancel caller context immediately; background process must not be tied to ctx.
	cancel()

	if !res.Background {
		t.Fatal("expected Background=true")
	}
	if res.PID <= 0 {
		t.Fatalf("expected positive PID, got %d", res.PID)
	}
	if res.ExitCode != nil {
		t.Fatalf("expected nil ExitCode for background run, got %v", *res.ExitCode)
	}

	raw, err := json.Marshal(res)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	if strings.Contains(string(raw), "exitCode") {
		t.Fatalf("expected exitCode omitted for background run, got %s", raw)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(marker)
		if err == nil && string(data) == "ok" {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("background script did not write marker file %s in time", marker)
}

func TestOSRunnerTimeout(t *testing.T) {
	r := &OSRunner{DefaultTimeout: 50 * time.Millisecond}
	res, err := r.Run(context.Background(), Request{
		Script: "printf 'before-sleep'; sleep 5",
	})
	if err != nil {
		t.Fatalf("expected nil error on timeout, got %v", err)
	}
	if !res.TimedOut {
		t.Fatal("expected TimedOut=true")
	}
	if res.ExitCode == nil || *res.ExitCode != -1 {
		t.Fatalf("expected ExitCode -1 on timeout, got %v", res.ExitCode)
	}
	if !strings.Contains(res.Stdout, "before-sleep") {
		t.Fatalf("expected partial stdout %q, got %q", "before-sleep", res.Stdout)
	}
}

func TestOSRunnerAllowlist(t *testing.T) {
	t.Run("command exact and basename matching", func(t *testing.T) {
		r := &OSRunner{AllowedCommands: []string{"echo", "/usr/local/bin/custom"}}

		if _, err := r.Run(context.Background(), Request{Command: "echo", Args: []string{"hi"}}); err != nil {
			t.Fatalf("expected echo allowed, got %v", err)
		}
		if _, err := r.Run(context.Background(), Request{Command: "/bin/echo", Args: []string{"hi"}}); err != nil {
			t.Fatalf("expected /bin/echo allowed by basename entry 'echo', got %v", err)
		}
		if _, err := r.Run(context.Background(), Request{Command: "custom"}); !errors.Is(err, ErrCommandNotAllowed) {
			t.Fatalf("expected ErrCommandNotAllowed for basename against full-path entry, got %v", err)
		}
		if _, err := r.Run(context.Background(), Request{Command: "ls"}); !errors.Is(err, ErrCommandNotAllowed) {
			t.Fatalf("expected ErrCommandNotAllowed for ls, got %v", err)
		}
	})

	t.Run("script allowlist rules", func(t *testing.T) {
		rDenied := &OSRunner{AllowedCommands: []string{"echo"}}
		if _, err := rDenied.Run(context.Background(), Request{Script: "echo hi"}); !errors.Is(err, ErrCommandNotAllowed) {
			t.Fatalf("expected ErrCommandNotAllowed for script when only echo allowed, got %v", err)
		}

		for _, allow := range [][]string{{"*"}, {"script"}, {"sh"}} {
			rAllowed := &OSRunner{AllowedCommands: allow}
			if _, err := rAllowed.Run(context.Background(), Request{Script: "echo hi"}); err != nil {
				t.Fatalf("expected script allowed with %v, got %v", allow, err)
			}
		}

		rShOnly := &OSRunner{AllowedCommands: []string{"sh"}}
		if _, err := rShOnly.Run(context.Background(), Request{Script: "echo hi", Shell: "bash"}); !errors.Is(err, ErrCommandNotAllowed) {
			t.Fatalf("expected ErrCommandNotAllowed for bash when only sh allowed, got %v", err)
		}
	})
}

func TestOSRunnerInvalidRequests(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "notadir.txt")
	if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	r := &OSRunner{}
	cases := []struct {
		name string
		req  Request
	}{
		{name: "empty request", req: Request{}},
		{name: "both command and script", req: Request{Command: "echo", Script: "echo hi"}},
		{name: "negative timeout", req: Request{Command: "echo", TimeoutSeconds: -1}},
		{name: "missing workingDir", req: Request{Command: "echo", WorkingDir: filepath.Join(dir, "missing")}},
		{name: "file as workingDir", req: Request{Command: "echo", WorkingDir: filePath}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := r.Run(context.Background(), tc.req)
			if !errors.Is(err, ErrInvalidRequest) {
				t.Fatalf("expected ErrInvalidRequest, got %v", err)
			}
		})
	}
}

func TestResolveCommandPS1(t *testing.T) {
	bin, args := resolveCommand(`C:\Scripts\My Script.ps1`, []string{"-Foo"})
	if runtime.GOOS == "windows" {
		if bin != "powershell.exe" {
			t.Fatalf("expected powershell.exe, got %q", bin)
		}
		wantArgs := []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", `C:\Scripts\My Script.ps1`, "-Foo"}
		if len(args) != len(wantArgs) {
			t.Fatalf("expected args %v, got %v", wantArgs, args)
		}
		for i := range wantArgs {
			if args[i] != wantArgs[i] {
				t.Fatalf("arg[%d] = %q, want %q", i, args[i], wantArgs[i])
			}
		}
	} else if bin != `C:\Scripts\My Script.ps1` {
		t.Fatalf("expected unchanged bin on non-windows, got %q", bin)
	}
}

func TestOSRunnerCommandNotFound(t *testing.T) {
	r := &OSRunner{}
	_, err := r.Run(context.Background(), Request{
		Command: "definitely-not-a-real-binary-xyz-12345",
	})
	if err == nil {
		t.Fatal("expected error when binary does not exist")
	}
	if errors.Is(err, ErrInvalidRequest) || errors.Is(err, ErrCommandNotAllowed) {
		t.Fatalf("unexpected sentinel error: %v", err)
	}
}
