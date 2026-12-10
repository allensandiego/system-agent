//go:build windows

package power

import "os/exec"

func (OSController) Shutdown() error {
	return exec.Command("shutdown", "/p").Start()
}

func (OSController) Reboot() error {
	return exec.Command("shutdown", "/r", "/t", "0").Start()
}
