package mihomo

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"sort"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// capNetAdmin is CAP_NET_ADMIN's bit number.
const capNetAdmin = 12

// TUNAvailability answers whether the client TUN can be turned on: Mihomo
// must hold CAP_NET_ADMIN (file capability, or the daemon runs as root and
// so does its child), and no other TUN device may be up, since two TUNs
// fighting over routes is the loop docs/CLIENT.md exists to remove.
func (m *Manager) TUNAvailability(ctx context.Context) clientprofile.TUNAvailability {
	availability := m.tunAvailability(ctx)
	availability.BypassReason = m.bypass.currentReason()
	return availability
}

func (m *Manager) tunAvailability(_ context.Context) clientprofile.TUNAvailability {
	if foreign := liveForeignTUNs(); len(foreign) > 0 {
		return clientprofile.TUNAvailability{Reason: clientprofile.TUNReasonForeignTUN, Foreign: foreign}
	}
	// mihomoCanCreateTUN reads only fields fixed by NewManager: no m.mu,
	// so this answers while an Apply runs (R15).
	if !m.mihomoCanCreateTUN() {
		return clientprofile.TUNAvailability{Reason: clientprofile.TUNReasonNoCapability}
	}
	return clientprofile.TUNAvailability{Available: true}
}

// mihomoCanCreateTUN reports whether the Mihomo this Manager runs holds
// CAP_NET_ADMIN, reading the binary's capability xattr afresh each call (an
// update swaps the inode). It reads only fields NewManager fixes and must
// not lock: the compiler calls it (Compiler.tunCapable) while Apply holds m.mu.
func (m *Manager) mihomoCanCreateTUN() bool {
	// A systemd managed data plane gets its capabilities from its unit, which
	// this process cannot read; trust the operator's unit there.
	if m.externalProcess || os.Geteuid() == 0 {
		return true
	}
	return m.available && binaryHasCapability(m.binary, capNetAdmin)
}

// liveForeignTUNs lists the foreign TUN devices up on this host now.
func liveForeignTUNs() []string {
	devices, err := net.Interfaces()
	if err != nil {
		return nil
	}
	return foreignTUNDevices(linuxSysClassNet, devices)
}

// foreignTUNDevices lists the up TUN devices other than hx-pxy's own, by the
// same sysfs test tunDevicePresent uses.
func foreignTUNDevices(sysClassNet string, devices []net.Interface) []string {
	names := make([]string, 0)
	for _, device := range devices {
		if device.Name == managedTUNDevice {
			continue
		}
		if tunDevicePresent(sysClassNet, []net.Interface{device}) {
			names = append(names, device.Name)
		}
	}
	sort.Strings(names)
	return names
}

// binaryHasCapability reads the security.capability extended attribute,
// what getcap prints, and reports whether the permitted set holds the bit.
func binaryHasCapability(path string, bit uint) bool {
	raw, err := readCapabilityXattr(path)
	if err != nil {
		return false
	}
	return capabilityPermitted(raw, bit)
}

// capabilityPermitted decodes struct vfs_cap_data: a 32-bit magic/version
// word, then {permitted, inheritable} pairs of 32-bit words, low word first.
func capabilityPermitted(raw []byte, bit uint) bool {
	if len(raw) < 12 {
		return false
	}
	word := bit / 32
	offset := 4 + int(word)*8
	if len(raw) < offset+4 {
		return false
	}
	permitted := binary.LittleEndian.Uint32(raw[offset : offset+4])
	return permitted&(1<<(bit%32)) != 0
}

var errNoCapability = errors.New("no file capability")
