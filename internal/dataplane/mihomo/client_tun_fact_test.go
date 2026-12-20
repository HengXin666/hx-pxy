package mihomo

import (
	"errors"
	"net"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestTUNFactReadsDocumentAndDevice(t *testing.T) {
	original := interfaceByName
	t.Cleanup(func() { interfaceByName = original })
	var device *net.Interface
	interfaceByName = func(name string) (*net.Interface, error) {
		if name != managedTUNDevice {
			t.Fatalf("looked up %q, want %q", name, managedTUNDevice)
		}
		if device == nil {
			return nil, errors.New("no such network interface")
		}
		return device, nil
	}
	manager := &Manager{lastCompiled: Compiled{TUNDevice: managedTUNDevice}}
	manager.publishLocked()

	if got := manager.tunFact(); got != (clientprofile.DataplaneTUN{InDocument: true}) {
		t.Fatalf("missing device: %+v", got)
	}
	device = &net.Interface{Name: managedTUNDevice}
	if got := manager.tunFact(); got.DeviceUp {
		t.Fatalf("down device reported up: %+v", got)
	}
	device = &net.Interface{Name: managedTUNDevice, Flags: net.FlagUp}
	if got := manager.tunFact(); got != (clientprofile.DataplaneTUN{InDocument: true, DeviceUp: true}) {
		t.Fatalf("up device: %+v", got)
	}

	manager.lastCompiled = Compiled{TUNWithheld: clientprofile.TUNReasonForeignTUN}
	manager.publishLocked()
	device = nil
	if got := manager.tunFact(); got != (clientprofile.DataplaneTUN{Withheld: true}) {
		t.Fatalf("withheld: %+v", got)
	}
}
