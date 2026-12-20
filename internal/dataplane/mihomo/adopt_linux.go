//go:build linux

package mihomo

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// processStartTime reads field 22 (starttime) of /proc/<pid>/stat.
func processStartTime(pid int) (uint64, error) {
	content, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, err
	}
	// comm (field 2) may hold spaces and parentheses; fields resume after the last ')'.
	end := bytes.LastIndexByte(content, ')')
	if end < 0 {
		return 0, errors.New("malformed /proc stat")
	}
	fields := strings.Fields(string(content[end+1:]))
	// fields[0] is field 3 (state), so field 22 is fields[19].
	if len(fields) < 20 {
		return 0, errors.New("short /proc stat")
	}
	return strconv.ParseUint(fields[19], 10, 64)
}

// processExecutable resolves /proc/<pid>/exe; deleted is true when the file
// was replaced or removed after the process started.
func processExecutable(pid int) (string, bool, error) {
	exe, err := os.Readlink(fmt.Sprintf("/proc/%d/exe", pid))
	if err != nil {
		return "", false, err
	}
	trimmed, deleted := strings.CutSuffix(exe, " (deleted)")
	return trimmed, deleted, nil
}

// findMihomoServing scans /proc for a Mihomo started as
// `mihomo -d <runtimeDir> -f <activePath>`; validation runs (-t) and other
// configs do not match.
func findMihomoServing(runtimeDir, activePath string) (processRecord, bool, bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return processRecord{}, false, false
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		content, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil || !servesRuntime(strings.Split(strings.TrimRight(string(content), "\x00"), "\x00"), runtimeDir, activePath) {
			continue
		}
		exe, deleted, err := processExecutable(pid)
		if err != nil || !strings.Contains(strings.ToLower(filepath.Base(exe)), "mihomo") {
			continue
		}
		startTime, err := processStartTime(pid)
		if err != nil {
			continue
		}
		return processRecord{PID: pid, StartTime: startTime, Binary: exe, Config: activePath}, deleted, true
	}
	return processRecord{}, false, false
}

func servesRuntime(args []string, runtimeDir, activePath string) bool {
	directory, config := "", ""
	for index := 1; index+1 < len(args); index++ {
		switch args[index] {
		case "-t":
			return false
		case "-d":
			directory = args[index+1]
		case "-f":
			config = args[index+1]
		}
	}
	return directory == runtimeDir && config == activePath
}

// watchExit feeds done when the process exits. The pidfd works for a process
// that is not our child; the goroutine is owned by the Manager and ends on the
// exit or when stop is called.
func watchExit(pid int, startTime uint64) (chan error, func(), error) {
	fd, err := unix.PidfdOpen(pid, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("pidfd_open %d: %w", pid, err)
	}
	// The pid may have been reused between the checks and pidfd_open.
	if !sameProcess(pid, startTime) {
		_ = unix.Close(fd)
		return nil, nil, errors.New("process changed before it could be watched")
	}
	done := make(chan error, 1)
	stopped := make(chan struct{})
	var once sync.Once
	stop := func() { once.Do(func() { close(stopped) }) }
	go func() {
		defer unix.Close(fd)
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		for {
			select {
			case <-stopped:
				return
			default:
			}
			n, err := unix.Poll(fds, int((250 * time.Millisecond).Milliseconds()))
			if err != nil && !errors.Is(err, unix.EINTR) {
				done <- fmt.Errorf("watch Mihomo exit: %w", err)
				close(done)
				return
			}
			if n > 0 {
				close(done)
				return
			}
		}
	}()
	return done, stop, nil
}
