//go:build windows

package process

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"

	goprocess "github.com/shirou/gopsutil/v4/process"
)

func terminateProcess(ctx context.Context, pid int32, force bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	if force {
		proc, err := os.FindProcess(int(pid))
		if err != nil {
			return mapWindowsTerminateErr(ctx, pid, err)
		}
		if err := proc.Kill(); err != nil {
			return mapWindowsTerminateErr(ctx, pid, err)
		}
		return nil
	}

	if err := exec.CommandContext(ctx, "taskkill", "/PID", strconv.Itoa(int(pid))).Run(); err != nil {
		return mapWindowsTerminateErr(ctx, pid, err)
	}

	return nil
}

func mapWindowsTerminateErr(ctx context.Context, pid int32, err error) error {
	if errors.Is(err, os.ErrProcessDone) {
		return ErrNotFound
	}
	if exists, exErr := goprocess.PidExistsWithContext(ctx, pid); exErr == nil && !exists {
		return ErrNotFound
	}
	return err
}
