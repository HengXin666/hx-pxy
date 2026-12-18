package mihomo

import (
	"net"
	"os"
	"path/filepath"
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

func TestTunDevicePresentNeedsAnUpTunDevice(t *testing.T) {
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
		if got := tunDevicePresent(root, testCase.devices); got != testCase.want {
			t.Errorf("%s: tunDevicePresent() = %v, want %v", testCase.name, got, testCase.want)
		}
	}
}
