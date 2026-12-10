package power

// Controller executes OS power operations.
type Controller interface {
	Shutdown() error
	Reboot() error
}

// OSController dispatches power commands for the current operating system.
type OSController struct{}
