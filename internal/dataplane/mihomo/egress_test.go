package mihomo

import (
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestParseDefaultRouteInterfaceUsesLowestActiveMetric(t *testing.T) {
	t.Parallel()
	routes := `Iface Destination Gateway Flags RefCnt Use Metric Mask MTU Window IRTT
tun0 00000000 00000000 0000 0 0 1 00000000 0 0 0
eth1 00000000 0100000A 0003 0 0 200 00000000 0 0 0
eth0 00000000 0100000A 0003 0 0 100 00000000 0 0 0
eth2 0000000A 00000000 0001 0 0 1 00FFFFFF 0 0 0
`
	name, err := parseDefaultRouteInterface(strings.NewReader(routes))
	if err != nil {
		t.Fatalf("parseDefaultRouteInterface() error = %v", err)
	}
	if name != "eth0" {
		t.Fatalf("interface = %q, want eth0", name)
	}
}

func TestParseDefaultRouteInterfaceRejectsMissingDefault(t *testing.T) {
	t.Parallel()
	_, err := parseDefaultRouteInterface(strings.NewReader("Iface Destination Gateway Flags RefCnt Use Metric Mask\neth0 0000000A 0 1 0 0 0 00FFFFFF\n"))
	if err == nil {
		t.Fatal("parseDefaultRouteInterface() error = nil, want rejection")
	}
}

func TestResolveEgressInterfaceAllowsExplicitDisable(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"off", "none", "disabled"} {
		name, err := ResolveEgressInterface(value)
		if err != nil || name != "" {
			t.Errorf("ResolveEgressInterface(%q) = %q, %v; want empty, nil", value, name, err)
		}
	}
}

func TestUpTUNDeviceNeedsAnUpTunDevice(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	flags := map[string]string{"Mihomo": "0x1001\n", "tun-down": "0x1001\n", "vnet0": "0x5002\n", "odd": "garbage\n"}
	for _, name := range []string{"wlo1", "Mihomo", "tun-down", "vnet0", "odd"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if value, ok := flags[name]; ok {
			if err := os.WriteFile(filepath.Join(root, name, "tun_flags"), []byte(value), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	up := net.FlagUp | net.FlagRunning
	wireless := net.Interface{Name: "wlo1", Flags: up}
	vmTap := net.Interface{Name: "vnet0", Flags: up}
	cases := []struct {
		name    string
		devices []net.Interface
		want    bool
	}{
		{"physical only", []net.Interface{wireless}, false},
		{"up tun", []net.Interface{wireless, {Name: "Mihomo", Flags: up}}, true},
		{"down tun", []net.Interface{wireless, {Name: "tun-down"}}, false},
		{"vm tap is not a capturing tun", []net.Interface{wireless, vmTap}, false},
		{"vm tap beside up tun", []net.Interface{wireless, vmTap, {Name: "Mihomo", Flags: up}}, true},
		{"unparsable flags count as tun", []net.Interface{wireless, {Name: "odd", Flags: up}}, true},
		{"no interfaces", nil, false},
	}
	for _, testCase := range cases {
		got := slices.ContainsFunc(testCase.devices, func(device net.Interface) bool { return upTUNDevice(root, device) })
		if got != testCase.want {
			t.Errorf("%s: upTUNDevice() on any = %v, want %v", testCase.name, got, testCase.want)
		}
	}
}

// fakeEgressHost is a host with the given up interfaces, a sysfs tree that
// marks tuns as TUN devices, and a main table whose default route leaves by
// wlo1
func fakeEgressHost(t *testing.T, devices []net.Interface, tuns ...string) egressHost {
	t.Helper()
	root := t.TempDir()
	for _, name := range tuns {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "tun_flags"), []byte("0x1001\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	routes := "Iface Destination Gateway Flags RefCnt Use Metric Mask MTU Window IRTT\n" +
		"wlo1 00000000 0105A8C0 0003 0 0 600 00000000 0 0 0\n"
	return egressHost{
		interfaces: func() ([]net.Interface, error) { return devices, nil },
		interfaceByName: func(name string) (*net.Interface, error) {
			for _, device := range devices {
				if device.Name == name {
					return &device, nil
				}
			}
			return nil, os.ErrNotExist
		},
		sysClassNet: root,
		mainRoutes:  func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(routes)), nil },
	}
}

// hx-pxy's own TUN must not pin the egress: Mihomo's auto-detect-interface
// follows a Wi-Fi switch at once, a pinned interface-name breaks dials until
// the next watch step re-applies the whole document (#51 R10).
func TestResolveEgressAutoIgnoresTheManagedTUN(t *testing.T) {
	t.Parallel()
	up := net.FlagUp | net.FlagRunning
	wireless := net.Interface{Name: "wlo1", Flags: up}
	own := net.Interface{Name: managedTUNDevice, Flags: up}
	foreign := net.Interface{Name: "Meta", Flags: up}

	got, err := fakeEgressHost(t, []net.Interface{wireless, own}, managedTUNDevice).resolve("auto")
	if err != nil || got != "" {
		t.Fatalf("only hx-pxy-tun up: resolve(auto) = %q, %v; want empty", got, err)
	}
	got, err = fakeEgressHost(t, []net.Interface{wireless, own, foreign}, managedTUNDevice, "Meta").resolve("auto")
	if err != nil || got != "wlo1" {
		t.Fatalf("foreign TUN up: resolve(auto) = %q, %v; want wlo1", got, err)
	}
	got, err = fakeEgressHost(t, []net.Interface{wireless}).resolve("auto")
	if err != nil || got != "" {
		t.Fatalf("no TUN: resolve(auto) = %q, %v; want empty", got, err)
	}
}
