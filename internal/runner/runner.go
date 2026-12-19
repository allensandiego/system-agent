package runner

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	defaultTimeout = 30 * time.Second
	maxOutputBytes = 1 << 20 // 1 MiB per stream
)

var (
	// ErrInvalidRequest indicates the command request failed validation.
	ErrInvalidRequest = errors.New("invalid command request")
	// ErrCommandNotAllowed indicates the requested command or script is not permitted by AllowedCommands.
	ErrCommandNotAllowed = errors.New("command not allowed")
)

// Request describes a command or inline script execution request.
type Request struct {
	Command        string            `json:"command"`
	Args           []string          `json:"args"`
	Script         string            `json:"script"`
	Shell          string            `json:"shell"`
	WorkingDir     string            `json:"workingDir"`
	Env            map[string]string `json:"env"`
	Background     bool              `json:"background"`
	TimeoutSeconds int               `json:"timeoutSeconds"`
}

// Result contains the outcome of executing a Request.
type Result struct {
	PID        int    `json:"pid"`
	Background bool   `json:"background"`
	ExitCode   *int   `json:"exitCode,omitempty"`
	Stdout     string `json:"stdout,omitempty"`
	Stderr     string `json:"stderr,omitempty"`
	TimedOut   bool   `json:"timedOut,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

// Runner executes command or script requests.
type Runner interface {
	Run(ctx context.Context, req Request) (Result, error)
}

// OSRunner executes commands on the host operating system.
type OSRunner struct {
	mu              sync.RWMutex
	AllowedCommands []string
	DefaultTimeout  time.Duration
}

// SetAllowedCommands updates the runner's command allowlist safely.
func (r *OSRunner) SetAllowedCommands(cmds []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.AllowedCommands = append([]string(nil), cmds...)
}

func (r *OSRunner) allowedCommands() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]string(nil), r.AllowedCommands...)
}

// Run validates, authorizes, and executes req on the host OS.
func (r *OSRunner) Run(ctx context.Context, req Request) (Result, error) {
	hasCmd := strings.TrimSpace(req.Command) != ""
	hasScript := strings.TrimSpace(req.Script) != ""
	if !hasCmd && !hasScript {
		return Result{}, fmt.Errorf("%w: either command or script is required", ErrInvalidRequest)
	}
	if hasCmd && hasScript {
		return Result{}, fmt.Errorf("%w: command and script cannot both be set", ErrInvalidRequest)
	}
	if req.TimeoutSeconds < 0 {
		return Result{}, fmt.Errorf("%w: timeoutSeconds cannot be negative", ErrInvalidRequest)
	}
	if req.WorkingDir != "" {
		info, err := os.Stat(req.WorkingDir)
		if err != nil {
			return Result{}, fmt.Errorf("%w: workingDir %q: %v", ErrInvalidRequest, req.WorkingDir, err)
		}
		if !info.IsDir() {
			return Result{}, fmt.Errorf("%w: workingDir %q is not a directory", ErrInvalidRequest, req.WorkingDir)
		}
	}

	allowed := r.allowedCommands()
	var bin string
	var args []string
	if hasCmd {
		if len(allowed) > 0 && !isCommandAllowed(req.Command, allowed) {
			return Result{}, fmt.Errorf("%w: %q", ErrCommandNotAllowed, req.Command)
		}
		bin, args = resolveCommand(req.Command, req.Args)
	} else {
		bin, args = resolveScriptCommand(req.Shell, req.Script)
		if len(allowed) > 0 && !isScriptAllowed(bin, allowed) {
			return Result{}, fmt.Errorf("%w: script shell %q", ErrCommandNotAllowed, bin)
		}
	}

	var env []string
	if len(req.Env) > 0 {
		env = mergeEnv(os.Environ(), req.Env)
	}

	if req.Background {
		cmd := exec.Command(bin, args...)
		cmd.Dir = req.WorkingDir
		cmd.Env = env
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		if err := cmd.Start(); err != nil {
			return Result{}, err
		}
		pid := cmd.Process.Pid
		go func() {
			_ = cmd.Wait()
		}()
		return Result{
			PID:        pid,
			Background: true,
		}, nil
	}

	timeout := r.DefaultTimeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if req.TimeoutSeconds > 0 {
		timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}

	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, bin, args...)
	cmd.WaitDelay = 500 * time.Millisecond
	cmd.Dir = req.WorkingDir
	cmd.Env = env

	stdout := newLimitedBuffer(maxOutputBytes)
	stderr := newLimitedBuffer(maxOutputBytes)
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	start := time.Now()
	err := cmd.Run()
	durationMs := time.Since(start).Milliseconds()

	pid := 0
	if cmd.Process != nil {
		pid = cmd.Process.Pid
	}

	if runCtx.Err() == context.DeadlineExceeded {
		code := -1
		return Result{
			PID:        pid,
			Background: false,
			ExitCode:   &code,
			Stdout:     stdout.String(),
			Stderr:     stderr.String(),
			TimedOut:   true,
			DurationMs: durationMs,
		}, nil
	}

	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code := exitErr.ExitCode()
			return Result{
				PID:        pid,
				Background: false,
				ExitCode:   &code,
				Stdout:     stdout.String(),
				Stderr:     stderr.String(),
				DurationMs: durationMs,
			}, nil
		}
		return Result{}, err
	}

	code := 0
	return Result{
		PID:        pid,
		Background: false,
		ExitCode:   &code,
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		DurationMs: durationMs,
	}, nil
}

func resolveScriptCommand(shell, script string) (string, []string) {
	bin := strings.TrimSpace(shell)
	if bin == "" {
		if runtime.GOOS == "windows" {
			bin = "cmd"
		} else {
			bin = "sh"
		}
	}

	base := strings.ToLower(strings.TrimSuffix(filepath.Base(bin), ".exe"))
	switch base {
	case "powershell", "pwsh":
		return bin, []string{"-NoProfile", "-NonInteractive", "-Command", script}
	case "cmd":
		return bin, []string{"/c", script}
	default:
		return bin, []string{"-c", script}
	}
}

func isCommandAllowed(command string, allowed []string) bool {
	for _, entry := range allowed {
		if entry == "" {
			continue
		}
		if matchesAllowedEntry(command, entry) {
			return true
		}
	}
	return false
}

func isScriptAllowed(shell string, allowed []string) bool {
	for _, entry := range allowed {
		if entry == "" {
			continue
		}
		if entry == "*" || entry == "script" {
			return true
		}
		if matchesAllowedEntry(shell, entry) {
			return true
		}
	}
	return false
}

func resolveCommand(bin string, args []string) (string, []string) {
	if runtime.GOOS == "windows" && strings.EqualFold(filepath.Ext(bin), ".ps1") {
		psArgs := make([]string, 0, 4+len(args))
		psArgs = append(psArgs, "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", bin)
		psArgs = append(psArgs, args...)
		return "powershell.exe", psArgs
	}
	return bin, args
}

func matchesAllowedEntry(target, entry string) bool {
	if entry == "*" {
		return true
	}
	if runtime.GOOS == "windows" {
		if strings.EqualFold(target, entry) {
			return true
		}
		if !strings.ContainsAny(entry, "/\\") && strings.EqualFold(filepath.Base(target), entry) {
			return true
		}
		return false
	}
	if target == entry {
		return true
	}
	if !strings.ContainsAny(entry, "/\\") && filepath.Base(target) == entry {
		return true
	}
	return false
}

func mergeEnv(base []string, overrides map[string]string) []string {
	merged := make([]string, 0, len(base)+len(overrides))
	indexByKey := make(map[string]int, len(base))

	normalizeKey := func(k string) string {
		if runtime.GOOS == "windows" {
			return strings.ToUpper(k)
		}
		return k
	}

	for _, entry := range base {
		k, _, ok := strings.Cut(entry, "=")
		if ok {
			indexByKey[normalizeKey(k)] = len(merged)
		}
		merged = append(merged, entry)
	}

	for k, v := range overrides {
		nk := normalizeKey(k)
		kv := k + "=" + v
		if idx, exists := indexByKey[nk]; exists {
			merged[idx] = kv
		} else {
			indexByKey[nk] = len(merged)
			merged = append(merged, kv)
		}
	}

	return merged
}

type limitedBuffer struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func newLimitedBuffer(limit int) *limitedBuffer {
	return &limitedBuffer{limit: limit}
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if remaining := b.limit - b.buf.Len(); remaining > 0 {
		if len(p) <= remaining {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:remaining])
		}
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
