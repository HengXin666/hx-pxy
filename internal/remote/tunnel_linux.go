//go:build linux

package remote

import (
	"os/exec"
	"syscall"
)

// configureTunnelProcess has the kernel kill ssh when the daemon dies, so a
// crashed daemon leaves no tunnel behind.
func configureTunnelProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}
