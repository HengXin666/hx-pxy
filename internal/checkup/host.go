package checkup

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Host is the machine the daemon runs on: its processes, the route to a
// public address, the system resolver and its nameservers, the clock and
// the remote tunnel units. Tests use a fake.
type Host interface {
	Processes() ([]Process, error)
	RouteDevice(context.Context) (string, error)
	Resolve(context.Context, string) ([]netip.Addr, error)
	Nameservers() ([]string, error)
	RemoteUnits() ([]string, error)
	ClockSkew(context.Context) (time.Duration, error)
}

// SystemHost reads /proc, runs `ip route get` and asks the system resolver;
// ResolvConf (default /etc/resolv.conf) and ConfigHome (the user's
// $XDG_CONFIG_HOME, for the systemd user units) are read as files.
type SystemHost struct {
	ProcRoot   string
	ResolvConf string
	ConfigHome string
}

// interestingComms are the processes a checkup reports: other Mihomo, Verge
// and the remote tunnels.
var interestingComms = append(append([]string{"clash-verge", "clash-verge-ser"}, foreignMihomoComms...), remoteComms...)

const maxProcesses = 65536

func (h SystemHost) Processes() ([]Process, error) {
	entries, err := os.ReadDir(h.ProcRoot)
	if err != nil {
		return nil, err
	}
	var found []Process
	for index, entry := range entries {
		if index >= maxProcesses {
			break
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(h.ProcRoot, entry.Name(), "comm"))
		if err != nil {
			continue
		}
		if comm := strings.TrimSpace(string(raw)); containsString(interestingComms, comm) {
			found = append(found, Process{PID: pid, Comm: comm})
		}
	}
	return found, nil
}

func (SystemHost) RouteDevice(ctx context.Context) (string, error) {
	output, err := exec.CommandContext(ctx, "ip", "route", "get", "1.1.1.1").Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "", errors.New("没有 ip 命令")
		}
		return "", err
	}
	return ParseRouteDevice(output)
}

// ParseRouteDevice reads the dev of `ip route get` output.
func ParseRouteDevice(output []byte) (string, error) {
	fields := strings.Fields(string(bytes.SplitN(output, []byte("\n"), 2)[0]))
	for index := 0; index+1 < len(fields); index++ {
		if fields[index] == "dev" {
			return fields[index+1], nil
		}
	}
	return "", errors.New("ip route get 没有 dev")
}

func (SystemHost) Resolve(ctx context.Context, name string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", name)
}
