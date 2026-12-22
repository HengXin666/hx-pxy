//go:build linux

package portforward

import (
	"os/exec"
	"syscall"
)

// configureProcess has the kernel stop ssh when the daemon dies, so a
// crashed daemon leaves no forward holding the port.
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}
