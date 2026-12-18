//go:build linux || darwin

package process

import (
	"context"
	"errors"
	"os"
	"syscall"
)

func terminateProcess(ctx context.Context, pid int32, force bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	proc, err := os.FindProcess(int(pid))
	if err != nil {
		return err
	}

	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}

	if err := proc.Signal(sig); err != nil {
		if errors.Is(err, os.ErrProcessDone) || errors.Is(err, syscall.ESRCH) {
			return ErrNotFound
		}
		return err
	}

	return nil
}
