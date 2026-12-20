package mihomo

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	linuxRouteTablePath = "/proc/net/route"
	linuxSysClassNet    = "/sys/class/net"
)

// ResolveEgressInterface returns the physical interface that the managed
// Mihomo process should bind for outbound traffic. Reading /proc/net/route
// intentionally uses the main routing table, which is not replaced by Clash
// style policy routing through a TUN device. auto binds nothing when the host
// has no foreign TUN device, since then nothing can capture the dials; hx-pxy's
// own TUN does not count, its auto-detect-interface already follows the
// default interface the moment it changes.
/*
受管 Mihomo 绑定物理出口以绕开宿主机 TUN, 无线网卡也绑定
.agents/notes/implemented/bug-fix/2026-12-14-egress-binding-bypasses-host-tun.md
*/
func ResolveEgressInterface(value string) (string, error) {
	return liveEgressHost().resolve(value)
}

// egressHost is what resolving the egress spec reads of the host; tests
// replace it with fixtures
type egressHost struct {
	interfaces      func() ([]net.Interface, error)
	interfaceByName func(string) (*net.Interface, error)
	sysClassNet     string
	mainRoutes      func() (io.ReadCloser, error)
}

func liveEgressHost() egressHost {
	return egressHost{
		interfaces:      net.Interfaces,
		interfaceByName: net.InterfaceByName,
		sysClassNet:     linuxSysClassNet,
		mainRoutes:      func() (io.ReadCloser, error) { return os.Open(linuxRouteTablePath) },
	}
}

func (h egressHost) resolve(value string) (string, error) {
	value = strings.TrimSpace(value)
	switch strings.ToLower(value) {
	case "off", "none", "disabled":
		return "", nil
	case "auto":
		devices, err := h.interfaces()
		if err != nil {
			return "", fmt.Errorf("list host interfaces: %w", err)
		}
		if len(foreignTUNDevices(h.sysClassNet, devices)) == 0 {
			return "", nil
		}
		file, err := h.mainRoutes()
		if err != nil {
			return "", fmt.Errorf("open Linux main route table: %w", err)
		}
		defer file.Close()
		value, err = parseDefaultRouteInterface(file)
		if err != nil {
			return "", err
		}
	case "":
		return "", errors.New("egress interface is required")
	}

	device, err := h.interfaceByName(value)
	if err != nil {
		return "", fmt.Errorf("resolve egress interface %q: %w", value, err)
	}
	if device.Flags&net.FlagUp == 0 {
		return "", fmt.Errorf("egress interface %q is down", value)
	}
	if device.Flags&net.FlagLoopback != 0 {
		return "", fmt.Errorf("egress interface %q is loopback", value)
	}
	return device.Name, nil
}

// iffTUN is the IFF_TUN bit of tun_flags; TAP devices carry IFF_TAP instead
const iffTUN = 0x0001

// tunDevicePresent reports whether any up interface is a layer 3 TUN device,
// the kind host proxies route host traffic through; TAP devices such as VM
// vnet ports carry guest frames and never capture host dials. The kernel
// exposes tun_flags under sysfs only for TUN and TAP devices; a value that
// cannot be read or parsed counts as TUN, since binding is the safe side
func tunDevicePresent(sysClassNet string, devices []net.Interface) bool {
	for _, device := range devices {
		if device.Flags&net.FlagUp == 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(sysClassNet, device.Name, "tun_flags"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return true
		}
		flags, err := strconv.ParseUint(strings.TrimSpace(string(raw)), 0, 32)
		if err != nil || flags&iffTUN != 0 {
			return true
		}
	}
	return false
}

func parseDefaultRouteInterface(reader io.Reader) (string, error) {
	scanner := bufio.NewScanner(io.LimitReader(reader, 1<<20))
	bestInterface := ""
	bestMetric := int(^uint(0) >> 1)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 8 || fields[1] != "00000000" || fields[7] != "00000000" {
			continue
		}
		flags, err := strconv.ParseUint(fields[3], 16, 32)
		if err != nil || flags&1 == 0 {
			continue
		}
		metric, err := strconv.Atoi(fields[6])
		if err != nil || metric < 0 {
			continue
		}
		if bestInterface == "" || metric < bestMetric || metric == bestMetric && fields[0] < bestInterface {
			bestInterface = fields[0]
			bestMetric = metric
		}
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read Linux main route table: %w", err)
	}
	if bestInterface == "" {
		return "", errors.New("Linux main route table has no active default route")
	}
	return bestInterface, nil
}
