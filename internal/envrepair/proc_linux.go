//go:build linux

package envrepair

import (
	"bufio"
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// readProcesses lists /proc; a process that vanishes mid-read is skipped.
func readProcesses(root string) []Process {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var processes []Process
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		if process, ok := readProcess(root, pid); ok {
			processes = append(processes, process)
		}
	}
	return processes
}

func readProcess(root string, pid int) (Process, bool) {
	directory := filepath.Join(root, strconv.Itoa(pid))
	stat, err := os.ReadFile(filepath.Join(directory, "stat"))
	if err != nil {
		return Process{}, false
	}
	// comm sits in parentheses and may contain spaces; fields follow the
	// last ')'. Field 22 (starttime) is index 19 after field 3.
	start, end := bytes.IndexByte(stat, '('), bytes.LastIndexByte(stat, ')')
	if start < 0 || end < start {
		return Process{}, false
	}
	fields := strings.Fields(string(stat[end+1:]))
	if len(fields) < 20 {
		return Process{}, false
	}
	startTime, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil {
		return Process{}, false
	}
	process := Process{PID: pid, StartTime: startTime, Comm: string(stat[start+1 : end]), UID: -1}
	if status, err := os.ReadFile(filepath.Join(directory, "status")); err == nil {
		for _, line := range strings.Split(string(status), "\n") {
			if rest, ok := strings.CutPrefix(line, "Uid:"); ok {
				if values := strings.Fields(rest); len(values) > 0 {
					process.UID, _ = strconv.Atoi(values[0])
				}
				break
			}
		}
	}
	if cmdline, err := os.ReadFile(filepath.Join(directory, "cmdline")); err == nil {
		process.Args = strings.Split(strings.TrimRight(string(cmdline), "\x00"), "\x00")
	}
	return process, true
}

// tcpListenState is TCP_LISTEN in /proc/net/tcp's st column.
const tcpListenState = "0A"

// listeningPorts reads /proc/net/tcp{,6} and finds the holder of each
// listening socket among the fd tables this user may read.
func listeningPorts(root string) map[int]Listener {
	ports := map[int]Listener{}
	byInode := map[string]int{}
	for _, name := range []string{"tcp", "tcp6"} {
		file, err := os.Open(filepath.Join(root, "net", name))
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		scanner.Scan() // header
		for scanner.Scan() {
			fields := strings.Fields(scanner.Text())
			if len(fields) < 10 || fields[3] != tcpListenState {
				continue
			}
			_, hexPort, _ := strings.Cut(fields[1], ":")
			port, err := strconv.ParseUint(hexPort, 16, 16)
			if err != nil {
				continue
			}
			uid, _ := strconv.Atoi(fields[7])
			if _, seen := ports[int(port)]; !seen {
				ports[int(port)] = Listener{UID: uid}
			}
			byInode["socket:["+fields[9]+"]"] = int(port)
		}
		_ = file.Close()
	}
	if len(byInode) == 0 {
		return ports
	}
	entries, _ := os.ReadDir(root)
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fdDir := filepath.Join(root, entry.Name(), "fd")
		fds, err := os.ReadDir(fdDir)
		if err != nil {
			continue
		}
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(fdDir, fd.Name()))
			if err != nil {
				continue
			}
			if port, ok := byInode[target]; ok && ports[port].PID == 0 {
				listener := ports[port]
				listener.PID = pid
				ports[port] = listener
			}
		}
	}
	return ports
}
