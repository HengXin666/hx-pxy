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
	_, startTime, err := processStat(pid)
	return startTime, err
}

// processStat reads state (field 3) and starttime (field 22) of
// /proc/<pid>/stat. Both stay readable for a non-dumpable process.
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
	// fields[0] is field 3 (state), so field 22 is fields[19].
	if len(fields) < 20 || fields[0] == "" {
		return 0, 0, errors.New("short /proc stat")
	}
	startTime, err := strconv.ParseUint(fields[19], 10, 64)
	return fields[0][0], startTime, err
}

// processLive reports whether pid is still the process that started at
// startTime and has not exited: a zombie waiting for its parent's wait no
// longer serves anything and must not be signalled or waited for.
func processLive(pid int, startTime uint64) bool {
	state, current, err := processStat(pid)
	return err == nil && current == startTime && state != 'Z' && state != 'X'
}

// processCommandLine is /proc/<pid>/cmdline split on NUL; it stays readable
// for a non-dumpable process, unlike /proc/<pid>/exe.
func processCommandLine(pid int) ([]string, error) {
	content, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.TrimRight(string(content), "\x00"), "\x00"), nil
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

// findMihomosServing scans /proc for every Mihomo started as
// `mihomo -d <runtimeDir> -f <activePath>`; validation runs (-t) and other
// configs do not match. A Mihomo with file capabilities (setcap for TUN) is
// not dumpable, so its /proc/<pid>/exe is unreadable: it is then known by its
// comm and argv[0], and deleted is reported false.
func findMihomosServing(runtimeDir, activePath string) []servingProcess {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var found []servingProcess
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		args, err := processCommandLine(pid)
		if err != nil || !servesRuntime(args, runtimeDir, activePath) {
			continue
		}
		exe, deleted, err := processExecutable(pid)
		if err != nil {
			exe, deleted = commandBinary(args), false
		}
		if !strings.Contains(strings.ToLower(filepath.Base(exe)), "mihomo") {
			continue
		}
		state, startTime, err := processStat(pid)
		if err != nil || state == 'Z' || state == 'X' {
			continue
		}
		found = append(found, servingProcess{
			record:  processRecord{PID: pid, StartTime: startTime, Binary: exe, Config: activePath},
			deleted: deleted,
		})
	}
	return found
}

// commandBinary is argv[0] resolved, which is the binary hx-pxyd started.
func commandBinary(args []string) string {
	if len(args) == 0 || args[0] == "" {
		return ""
	}
	return resolvedExecutable(args[0])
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
