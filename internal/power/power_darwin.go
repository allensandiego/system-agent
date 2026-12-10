//go:build darwin

package power

import "os/exec"

func (OSController) Shutdown() error {
	return exec.Command("shutdown", "-h", "now").Start()
}

func (OSController) Reboot() error {
	return exec.Command("shutdown", "-r", "now").Start()
}
