//go:build !linux

package portforward

import "os/exec"

// configureProcess has nothing to set outside Linux; Run still stops every
// ssh on a clean exit.
func configureProcess(*exec.Cmd) {}
