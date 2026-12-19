//go:build !windows

package system

import "os/exec"

func hideCommandWindow(_ *exec.Cmd) {}
