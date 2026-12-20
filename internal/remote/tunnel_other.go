//go:build !linux

package remote

import "os/exec"

// configureTunnelProcess has nothing to set outside Linux; closeAll still
// stops every tunnel on a clean exit.
func configureTunnelProcess(*exec.Cmd) {}
