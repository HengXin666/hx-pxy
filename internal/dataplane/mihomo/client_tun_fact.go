package mihomo

import (
	"net"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

/*
R13: /status 报事实, 不只报开关 (tun.active)
docs/RELIABILITY.md R13
*/

// interfaceByName is net.InterfaceByName; tests replace it so the TUN fact
// is checked without root or a real device.
var interfaceByName = net.InterfaceByName

// tunFact is what the running document does with the managed TUN: whether
// it carries it, whether the compiler withheld it, and whether the device
// is up now. The document fields are read under m.mu like every other
// lastCompiled reader; the device lookup runs outside the lock.
func (m *Manager) tunFact() clientprofile.DataplaneTUN {
	m.mu.Lock()
	fact := clientprofile.DataplaneTUN{
		InDocument: m.lastCompiled.TUNDevice != "",
		Withheld:   m.lastCompiled.TUNWithheld,
	}
	m.mu.Unlock()
	if device, err := interfaceByName(managedTUNDevice); err == nil {
		fact.DeviceUp = device.Flags&net.FlagUp != 0
	}
	return fact
}
