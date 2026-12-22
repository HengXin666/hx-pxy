//go:build linux

package portforward

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// adoptSupported: /proc and pidfd let a new hx-pxyd recognise and watch the
// ssh an earlier one left running.
const adoptSupported = true

// configureProcess puts a detached ssh in its own session, so it outlives
// the daemon and a signal to the daemon's process group (Ctrl+C in run.sh);
// without a state directory to record it in, the kernel stops ssh when the
// daemon dies instead, so a crashed daemon leaves no forward holding the port.
func configureProcess(cmd *exec.Cmd, detached bool) {
	if detached {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		return
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}

// processStat reads state (field 3) and starttime (field 22) of /proc/<pid>/stat.
func processStat(pid int) (byte, uint64, error) {
	content, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, 0, err
	}
	// comm (field 2) may hold spaces and parentheses; fields resume after the last ')'.
	end := bytes.LastIndexByte(content, ')')
	if end < 0 {
		return 0, 0, errors.New("malformed /proc stat")
	}
	fields := strings.Fields(string(content[end+1:]))
	if len(fields) < 20 || fields[0] == "" {
		return 0, 0, errors.New("short /proc stat")
	}
	startTime, err := strconv.ParseUint(fields[19], 10, 64)
	return fields[0][0], startTime, err
}

func processStartTime(pid int) (uint64, error) {
	_, startTime, err := processStat(pid)
	return startTime, err
}

// processLive: pid is still the process that started at startTime and has
// not exited (a zombie forwards nothing).
func processLive(pid int, startTime uint64) bool {
	state, current, err := processStat(pid)
	return err == nil && current == startTime && state != 'Z' && state != 'X'
}

// processCommandLine is /proc/<pid>/cmdline split on NUL.
func processCommandLine(pid int) ([]string, error) {
	content, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(string(content), "\x00"), "\x00"), nil
}

// watchProcess watches a process this daemon did not start through a pidfd:
// done closes when it exits, signal reaches exactly that process (never a
// reused pid), and stop ends the watcher. The watcher goroutine is owned by
// the returned sshProcess and ends on the exit or on stop.
func watchProcess(pid int, startTime uint64) (done <-chan struct{}, signal func(os.Signal) error, stop func(), err error) {
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("pidfd_open %d: %w", pid, err)
	}
	// The pid may have been reused between the checks and pidfd_open.
	if !processLive(pid, startTime) {
		_ = unix.Close(fd)
		return nil, nil, nil, errors.New("process changed before it could be watched")
	}
	var mu sync.Mutex
	closed := false
	closeFD := func() {
		mu.Lock()
		defer mu.Unlock()
		if !closed {
			closed = true
			_ = unix.Close(fd)
		}
	}
	exited := make(chan struct{})
	stopped := make(chan struct{})
	var once sync.Once
	stop = func() { once.Do(func() { close(stopped) }) }
	signal = func(sig os.Signal) error {
		number, ok := sig.(syscall.Signal)
		if !ok {
			return errors.New("unsupported signal")
		}
		mu.Lock()
		defer mu.Unlock()
		if closed {
			return os.ErrProcessDone
		}
		return unix.PidfdSendSignal(fd, number, nil, 0)
	}
	go func() {
		defer closeFD()
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		for {
			select {
			case <-stopped:
				return
			default:
			}
			n, err := unix.Poll(fds, int((250 * time.Millisecond).Milliseconds()))
			if (err == nil && n > 0) || (err != nil && !errors.Is(err, unix.EINTR)) {
				close(exited)
				return
			}
		}
	}()
	return exited, signal, stop, nil
}

// signalProcess sends sig to pid if it is still the process started at startTime.
func signalProcess(pid int, startTime uint64, sig syscall.Signal) {
	if processLive(pid, startTime) {
		_ = syscall.Kill(pid, sig)
	}
}
