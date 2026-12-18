package process

import (
	"cmp"
	"context"
	"errors"
	"os"
	"slices"
	"strings"

	goprocess "github.com/shirou/gopsutil/v4/process"
)

var (
	// ErrInvalidPID indicates a non-positive process ID.
	ErrInvalidPID = errors.New("invalid pid: must be greater than 0")
	// ErrSelfTerminate indicates an attempt to terminate the current agent process.
	ErrSelfTerminate = errors.New("cannot terminate self process")
	// ErrNotFound indicates the target process does not exist.
	ErrNotFound = errors.New("process not found")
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
type OSManager struct{}

// List returns running processes sorted by PID ascending.
// When nameFilter is non-empty, only processes whose name contains nameFilter
// (case-insensitive) are included.
func (OSManager) List(ctx context.Context, nameFilter string) ([]Info, error) {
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
func (OSManager) Terminate(ctx context.Context, pid int32, force bool) (TerminateResult, error) {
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

	if err := terminateProcess(ctx, pid, force); err != nil {
		return TerminateResult{}, err
	}

	return TerminateResult{
		PID:        pid,
		Terminated: true,
		Force:      force,
	}, nil
}
