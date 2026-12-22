//go:build !linux

package portforward

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// adoptSupported is false: without /proc and pidfd a new daemon cannot
// recognise the ssh an old one left, so ssh stays a plain child and Run
// stops every one on exit.
const adoptSupported = false

var errAdoptUnsupported = errors.New("adopting a running ssh needs Linux /proc and pidfd")

func configureProcess(*exec.Cmd, bool) {}

func processStartTime(int) (uint64, error) { return 0, errAdoptUnsupported }

func processLive(int, uint64) bool { return false }

func processCommandLine(int) ([]string, error) { return nil, errAdoptUnsupported }

func watchProcess(int, uint64) (<-chan struct{}, func(os.Signal) error, func(), error) {
	return nil, nil, nil, errAdoptUnsupported
}

func signalProcess(int, uint64, syscall.Signal) {}
