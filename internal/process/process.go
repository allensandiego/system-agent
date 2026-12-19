package process

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	goprocess "github.com/shirou/gopsutil/v4/process"
)

var (
	// ErrInvalidPID indicates a non-positive process ID.
	ErrInvalidPID = errors.New("invalid pid: must be greater than 0")
	// ErrSelfTerminate indicates an attempt to terminate the current agent process.
	ErrSelfTerminate = errors.New("cannot terminate self process")
	// ErrNotFound indicates the target process does not exist.
	ErrNotFound = errors.New("process not found")
	// ErrProcessNotAllowed indicates the target process is not permitted by AllowedPatterns.
	ErrProcessNotAllowed = errors.New("process not allowed")
)

// Info describes a running OS process.
type Info struct {
	PID     int32  `json:"pid"`
	Name    string `json:"name"`
	Cmdline string `json:"cmdline,omitempty"`
}

// TerminateResult describes the outcome of a process termination attempt.
type TerminateResult struct {
	PID        int32 `json:"pid"`
	Terminated bool  `json:"terminated"`
	Force      bool  `json:"force"`
}

// Manager lists and terminates OS processes.
type Manager interface {
	List(ctx context.Context, nameFilter string) ([]Info, error)
	Terminate(ctx context.Context, pid int32, force bool) (TerminateResult, error)
}

// OSManager implements Manager against the host operating system.
type OSManager struct {
	mu              sync.RWMutex
	AllowedPatterns []string
}

// SetAllowedPatterns updates the process manager's allowlist patterns safely.
func (m *OSManager) SetAllowedPatterns(patterns []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.AllowedPatterns = append([]string(nil), patterns...)
}

func (m *OSManager) allowedPatterns() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]string(nil), m.AllowedPatterns...)
}

// List returns running processes sorted by PID ascending.
// When nameFilter is non-empty, only processes whose name contains nameFilter
// (case-insensitive) are included.
func (m *OSManager) List(ctx context.Context, nameFilter string) ([]Info, error) {
	procs, err := goprocess.ProcessesWithContext(ctx)
	if err != nil {
		return nil, err
	}

	filter := strings.ToLower(nameFilter)
	infos := make([]Info, 0, len(procs))

	for _, p := range procs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		name, err := p.NameWithContext(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// Skip processes that exit mid-scan or cannot be inspected.
			continue
		}

		if filter != "" && !strings.Contains(strings.ToLower(name), filter) {
			continue
		}

		cmdline, _ := p.CmdlineWithContext(ctx)

		patterns := m.allowedPatterns()
		if len(patterns) > 0 && !isProcessAllowed(name, cmdline, patterns) {
			continue
		}

		infos = append(infos, Info{
			PID:     p.Pid,
			Name:    name,
			Cmdline: cmdline,
		})
	}

	slices.SortFunc(infos, func(a, b Info) int {
		return cmp.Compare(a.PID, b.PID)
	})

	return infos, nil
}

// Terminate sends a termination signal to pid (or kills it forcefully when force is true).
func (m *OSManager) Terminate(ctx context.Context, pid int32, force bool) (TerminateResult, error) {
	if pid <= 0 {
		return TerminateResult{}, ErrInvalidPID
	}
	if pid == int32(os.Getpid()) {
		return TerminateResult{}, ErrSelfTerminate
	}

	exists, err := goprocess.PidExistsWithContext(ctx, pid)
	if err != nil {
		return TerminateResult{}, err
	}
	if !exists {
		return TerminateResult{}, ErrNotFound
	}

	patterns := m.allowedPatterns()
	if len(patterns) > 0 {
		p, err := goprocess.NewProcessWithContext(ctx, pid)
		if err != nil {
			return TerminateResult{}, ErrNotFound
		}
		name, _ := p.NameWithContext(ctx)
		cmdline, _ := p.CmdlineWithContext(ctx)
		if !isProcessAllowed(name, cmdline, patterns) {
			return TerminateResult{}, ErrProcessNotAllowed
		}
	}

	if err := terminateProcess(ctx, pid, force); err != nil {
		return TerminateResult{}, err
	}

	return TerminateResult{
		PID:        pid,
		Terminated: true,
		Force:      force,
	}, nil
}

func isProcessAllowed(name, cmdline string, patterns []string) bool {
	nameLower := strings.ToLower(strings.TrimSpace(name))
	cmdLower := strings.ToLower(strings.TrimSpace(cmdline))

	for _, raw := range patterns {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		pLower := strings.ToLower(p)
		baseLower := strings.ToLower(filepath.Base(p))

		if nameLower == pLower || nameLower == baseLower {
			return true
		}
		if cmdLower != "" && (strings.Contains(cmdLower, pLower) || (baseLower != "" && strings.Contains(cmdLower, baseLower))) {
			return true
		}
	}
	return false
}
