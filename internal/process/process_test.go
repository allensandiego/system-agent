package process

import (
	"context"
	"errors"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	time.Sleep(60 * time.Second)
	os.Exit(0)
}

func spawnHelperProcess(t *testing.T) *exec.Cmd {
	t.Helper()

	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperProcess$")
	cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1")
	if err := cmd.Start(); err != nil {
		t.Fatalf("failed to start helper process: %v", err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})
	return cmd
}

func TestOSManager_TerminateValidation(t *testing.T) {
	ctx := context.Background()
	mgr := OSManager{}

	tests := []struct {
		name    string
		pid     int32
		wantErr error
	}{
		{name: "zero pid", pid: 0, wantErr: ErrInvalidPID},
		{name: "negative pid", pid: -1, wantErr: ErrInvalidPID},
		{name: "self pid", pid: int32(os.Getpid()), wantErr: ErrSelfTerminate},
		{name: "non-existent pid", pid: math.MaxInt32 - 1, wantErr: ErrNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := mgr.Terminate(ctx, tc.pid, false)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Terminate(%d) error = %v, want %v", tc.pid, err, tc.wantErr)
			}
		})
	}
}

func TestOSManager_List(t *testing.T) {
	ctx := context.Background()
	mgr := OSManager{}
	selfPID := int32(os.Getpid())

	infos, err := mgr.List(ctx, "")
	if err != nil {
		t.Fatalf("List(\"\") failed: %v", err)
	}
	if len(infos) == 0 {
		t.Fatal("List(\"\") returned no processes")
	}

	var selfName string
	for i, info := range infos {
		if i > 0 && infos[i-1].PID > info.PID {
			t.Fatalf("processes not sorted ascending at index %d: %d > %d", i, infos[i-1].PID, info.PID)
		}
		if info.PID == selfPID {
			selfName = info.Name
		}
	}
	if selfName == "" {
		t.Fatalf("current process PID %d not found in List output", selfPID)
	}

	// Verify case-insensitive nameFilter finds the current process.
	filtered, err := mgr.List(ctx, strings.ToUpper(selfName))
	if err != nil {
		t.Fatalf("List with filter failed: %v", err)
	}
	foundSelf := false
	for _, info := range filtered {
		if !strings.Contains(strings.ToLower(info.Name), strings.ToLower(selfName)) {
			t.Fatalf("filtered result %q does not match filter %q", info.Name, selfName)
		}
		if info.PID == selfPID {
			foundSelf = true
		}
	}
	if !foundSelf {
		t.Fatalf("current process PID %d not found when filtering by %q", selfPID, strings.ToUpper(selfName))
	}

	// Verify non-matching filter returns empty slice.
	empty, err := mgr.List(ctx, "__nonexistent_process_filter_xyz__")
	if err != nil {
		t.Fatalf("List with unmatched filter failed: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("expected 0 processes for unmatched filter, got %d", len(empty))
	}
}

func TestOSManager_TerminateChildForce(t *testing.T) {
	ctx := context.Background()
	mgr := OSManager{}
	cmd := spawnHelperProcess(t)
	pid := int32(cmd.Process.Pid)

	res, err := mgr.Terminate(ctx, pid, true)
	if err != nil {
		t.Fatalf("Terminate(%d, true) failed: %v", pid, err)
	}
	if res.PID != pid || !res.Terminated || !res.Force {
		t.Fatalf("unexpected TerminateResult: %+v", res)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	select {
	case <-waitDone:
	case <-time.After(5 * time.Second):
		t.Fatalf("child process %d did not exit after force terminate", pid)
	}

	if _, err := mgr.Terminate(ctx, pid, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after process exited, got %v", err)
	}
}

func TestOSManager_TerminateChildGraceful(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("graceful taskkill without /F requires a window message loop on Windows")
	}

	ctx := context.Background()
	mgr := OSManager{}
	cmd := spawnHelperProcess(t)
	pid := int32(cmd.Process.Pid)

	res, err := mgr.Terminate(ctx, pid, false)
	if err != nil {
		t.Fatalf("Terminate(%d, false) failed: %v", pid, err)
	}
	if res.PID != pid || !res.Terminated || res.Force {
		t.Fatalf("unexpected TerminateResult: %+v", res)
	}

	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	select {
	case <-waitDone:
	case <-time.After(5 * time.Second):
		t.Fatalf("child process %d did not exit after graceful terminate", pid)
	}
}
