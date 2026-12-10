//go:build linux

package power

import "os/exec"

func (OSController) Shutdown() error {
	if _, err := exec.LookPath("systemctl"); err == nil {
		return exec.Command("systemctl", "poweroff").Start()
	}
	return exec.Command("shutdown", "-h", "now").Start()
}

func (OSController) Reboot() error {
	if _, err := exec.LookPath("systemctl"); err == nil {
		return exec.Command("systemctl", "reboot").Start()
	}
	return exec.Command("shutdown", "-r", "now").Start()
}
