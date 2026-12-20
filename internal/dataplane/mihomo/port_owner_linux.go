//go:build linux

package mihomo

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// portOwnershipKnown is true on Linux: /proc names the process behind a
// listening socket, so readiness checks that the socket is Mihomo's own.
const portOwnershipKnown = true

// tcpListenState is TCP_LISTEN in /proc/net/tcp's st column.
const tcpListenState = "0A"

// listeningInodes is the socket inodes listening on port in this network
// namespace, IPv4 and IPv6, each with the uid that owns the socket.
func listeningInodes(port int) map[string]string {
	inodes := make(map[string]string)
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		file, err := os.Open(path)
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
			_, hexPort, found := strings.Cut(fields[1], ":")
			if !found {
				continue
			}
			value, err := strconv.ParseUint(hexPort, 16, 16)
			if err != nil || int(value) != port || fields[9] == "0" {
				continue
			}
			inodes["socket:["+fields[9]+"]"] = fields[7]
		}
		_ = file.Close()
	}
	return inodes
}

// holdsSocket reports whether pid has one of the socket links open; a
// directory it may not read counts as no.
func holdsSocket(pid string, links map[string]string) bool {
	held, _ := readSocketLinks(pid, links)
	return held
}

// readSocketLinks is holdsSocket plus whether pid's fd table was readable.
func readSocketLinks(pid string, links map[string]string) (bool, bool) {
	directory := filepath.Join("/proc", pid, "fd")
	entries, err := os.ReadDir(directory)
	if err != nil {
		return false, false
	}
	for _, entry := range entries {
		target, err := os.Readlink(filepath.Join(directory, entry.Name()))
		if err != nil {
			continue
		}
		if _, ok := links[target]; ok {
			return true, true
		}
	}
	return false, true
}

// portOwnedBy reports whether pid holds a socket listening on port. A Mihomo
// with file capabilities (setcap for TUN) is not dumpable, so its fd table is
// root-owned and unreadable even to its own user; the socket's uid then
// decides: our uid counts as ours, any other (Verge's root service) does not.
func portOwnedBy(pid, port int) bool {
	links := listeningInodes(port)
	if len(links) == 0 {
		return false
	}
	held, readable := readSocketLinks(strconv.Itoa(pid), links)
	if readable {
		return held
	}
	uid := strconv.Itoa(os.Getuid())
	if processUID(pid) != uid {
		return false
	}
	for _, owner := range links {
		if owner == uid {
			return true
		}
	}
	return false
}

// portOwner is the process listening on port and its comm; pid 0 when no
// process we may inspect holds it (a root-owned service, another namespace).
func portOwner(port int) (int, string) {
	links := listeningInodes(port)
	if len(links) == 0 {
		return 0, ""
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, ""
	}
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 || !holdsSocket(entry.Name(), links) {
			continue
		}
		comm, _ := os.ReadFile(filepath.Join("/proc", entry.Name(), "comm"))
		return pid, strings.TrimSpace(string(comm))
	}
	return 0, ""
}

// processUID is pid's real uid from /proc/<pid>/status, readable for any
// process; empty when it cannot be read.
func processUID(pid int) string {
	status, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "status"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(status), "\n") {
		if fields := strings.Fields(line); len(fields) > 1 && fields[0] == "Uid:" {
			return fields[1]
		}
	}
	return ""
}
