package mihomo

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The host every TUN classification test runs on: wlo1 is the Wi-Fi with
// the main default route, the others are TUN devices by sysfs tun_flags.
const (
	indexWLO1      = 2
	indexTailscale = 5
	indexMeta      = 7
	indexOurs      = 9
	indexOpenVPN   = 11
)

func tunHostFixture(t *testing.T) (string, []net.Interface) {
	t.Helper()
	root := t.TempDir()
	up := net.FlagUp | net.FlagRunning
	devices := []net.Interface{
		{Index: indexWLO1, Name: "wlo1", Flags: up},
		{Index: indexTailscale, Name: "tailscale0", Flags: up},
		{Index: indexMeta, Name: "Meta", Flags: up},
		{Index: indexOurs, Name: managedTUNDevice, Flags: up},
		{Index: indexOpenVPN, Name: "tun0", Flags: up},
	}
	for _, device := range devices {
		if err := os.MkdirAll(filepath.Join(root, device.Name), 0o755); err != nil {
			t.Fatal(err)
		}
		if device.Name == "wlo1" {
			continue
		}
		if err := os.WriteFile(filepath.Join(root, device.Name, "tun_flags"), []byte("0x1001\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, devices
}

func pick(devices []net.Interface, names ...string) []net.Interface {
	var out []net.Interface
	for _, device := range devices {
		if device.Name == "wlo1" || slices.Contains(names, device.Name) {
			out = append(out, device)
		}
	}
	return out
}

func route(table uint32, dst string, index int) policyRoute {
	return policyRoute{Table: table, Dst: netip.MustParsePrefix(dst), OutIndex: index}
}

// routingFixture is `ip rule` (the tables rules look up) plus `ip route show
// table all`: main / default / local are always there, wlo1 holds the main
// default route.
func routingFixture(tables []uint32, routes ...policyRoute) func() (*hostRouting, error) {
	return func() (*hostRouting, error) {
		view := &hostRouting{RuleTables: map[uint32]struct{}{255: {}, 254: {}, 253: {}}}
		for _, table := range tables {
			view.RuleTables[table] = struct{}{}
		}
		view.Routes = append([]policyRoute{
			route(254, "0.0.0.0/0", indexWLO1), route(254, "192.168.5.0/24", indexWLO1),
			route(255, "192.168.5.189/32", indexWLO1),
		}, routes...)
		return view, nil
	}
}

// Tailscale without an exit node: rules 5210-5270, table 52 holds the tailnet
// peers and MagicDNS only.
var tailscaleRoutes = []policyRoute{
	route(52, "100.100.100.100/32", indexTailscale), route(52, "100.101.2.3/32", indexTailscale),
	route(52, "fd7a:115c:a1e0::/48", indexTailscale), route(255, "100.90.1.1/32", indexTailscale),
}

// Clash Verge's Mihomo: table 2022 holds 0/0 minus its route-exclude-address.
var metaRoutes = []policyRoute{
	route(2022, "0.0.0.0/5", indexMeta), route(2022, "8.0.0.0/7", indexMeta), route(2022, "11.0.0.0/8", indexMeta),
	route(2022, "12.0.0.0/6", indexMeta), route(2022, "16.0.0.0/4", indexMeta), route(2022, "32.0.0.0/3", indexMeta),
	route(2022, "64.0.0.0/2", indexMeta), route(2022, "128.0.0.0/1", indexMeta), route(2022, "::/1", indexMeta),
}

func TestClassifyHostTUNs(t *testing.T) {
	root, devices := tunHostFixture(t)
	cases := []struct {
		name        string
		up          []string
		routing     func() (*hostRouting, error)
		conflicting []string
		coexisting  []string
	}{
		{"tailscale with only its table 52 rules coexists", []string{"tailscale0"},
			routingFixture([]uint32{52}, tailscaleRoutes...), nil, []string{"tailscale0"}},
		{"tailscale exit node takes over the default", []string{"tailscale0"},
			routingFixture([]uint32{52}, append(slices.Clone(tailscaleRoutes), route(52, "0.0.0.0/0", indexTailscale))...),
			[]string{"tailscale0"}, nil},
		{"Meta with its table 2022 rules conflicts", []string{"Meta"},
			routingFixture([]uint32{2022}, metaRoutes...), []string{"Meta"}, nil},
		{"Meta's table without a rule routes nothing", []string{"Meta"},
			routingFixture(nil, metaRoutes...), nil, []string{"Meta"}},
		{"OpenVPN redirect-gateway def1 conflicts", []string{"tun0"},
			routingFixture(nil, route(254, "0.0.0.0/1", indexOpenVPN), route(254, "128.0.0.0/1", indexOpenVPN)),
			[]string{"tun0"}, nil},
		{"split OpenVPN coexists", []string{"tun0"},
			routingFixture(nil, route(254, "10.8.0.0/24", indexOpenVPN)), nil, []string{"tun0"}},
		{"IPv6-only takeover of the global space conflicts", []string{"tun0"},
			routingFixture(nil, route(254, "2000::/4", indexOpenVPN), route(254, "3000::/4", indexOpenVPN)),
			[]string{"tun0"}, nil},
		{"unreadable routing keeps every foreign TUN conflicting", []string{"tailscale0", "Meta"},
			func() (*hostRouting, error) { return nil, errors.New("netlink: permission denied") },
			[]string{"Meta", "tailscale0"}, nil},
		{"our own TUN is neither", []string{managedTUNDevice},
			func() (*hostRouting, error) { t.Fatal("routing read with only our TUN up"); return nil, nil }, nil, nil},
	}
	for _, testCase := range cases {
		tuns := classifyHostTUNs(root, pick(devices, testCase.up...), testCase.routing)
		if got := tuns.conflicting(); !slices.Equal(got, append([]string{}, testCase.conflicting...)) {
			t.Errorf("%s: conflicting = %v, want %v", testCase.name, got, testCase.conflicting)
		}
		if got := tuns.named(tunCoexisting); !slices.Equal(got, append([]string{}, testCase.coexisting...)) {
			t.Errorf("%s: coexisting = %v, want %v", testCase.name, got, testCase.coexisting)
		}
	}
}

func TestCoexistingTUNRoutesAreItsNetworks(t *testing.T) {
	root, devices := tunHostFixture(t)
	tuns := classifyHostTUNs(root, pick(devices, "tailscale0", managedTUNDevice),
		routingFixture([]uint32{52}, append(slices.Clone(tailscaleRoutes), route(52, "100.64.0.0/10", indexTailscale))...))
	want := []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("fd7a:115c:a1e0::/48")}
	if got := tuns.coexistingRoutes(); !slices.Equal(got, want) {
		t.Fatalf("coexisting routes = %v, want %v", got, want)
	}
}

// Tailscale up beside an enabled client TUN: the TUN stays available and
// on, the tailnet stays off its routes, and the egress stays unbound.
func TestTailscaleCoexistsWithTheClientTUN(t *testing.T) {
	root, devices := tunHostFixture(t)
	host := pick(devices, "tailscale0")
	routing := routingFixture([]uint32{52}, tailscaleRoutes...)

	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := NewManager(compiler, filepath.Join(t.TempDir(), "mihomo"), filepath.Join(t.TempDir(), "active.yaml"),
		slog.New(slog.NewTextHandler(io.Discard, nil)), WithExternalProcess(true))
	if err != nil {
		t.Fatal(err)
	}
	compiler.foreignTUNs = func() []string { return classifyHostTUNs(root, host, routing).conflicting() }
	compiler.hostTUNs = func() hostTUNs { return classifyHostTUNs(root, host, routing) }
	if availability := manager.tunAvailability(context.Background()); !availability.Available || len(availability.Foreign) != 0 {
		t.Fatalf("availability = %+v, want available with tailscale0 coexisting", availability)
	}

	compiler.SetClientSource(staticClientSource{document: clientTestDocument()})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() = %v", err)
	}
	if compiled.TUNDevice != managedTUNDevice || compiled.TUNWithheld != "" {
		t.Fatalf("device = %q withheld = %q, want the client TUN on", compiled.TUNDevice, compiled.TUNWithheld)
	}
	excludes := toStringList(decodeDocument(t, compiled.YAML)["tun"].(map[string]any)["route-exclude-address"])
	for _, want := range []string{"100.101.2.3/32", "100.100.100.100/32", "fd7a:115c:a1e0::/48", "192.168.0.0/16"} {
		if !slices.Contains(excludes, want) {
			t.Fatalf("route-exclude-address = %v, missing %s", excludes, want)
		}
	}

	egress := fakeEgressHost(t, host, "tailscale0")
	egress.routing = routing
	if got, err := egress.resolve("auto"); err != nil || got != "" {
		t.Fatalf("resolve(auto) with tailscale0 coexisting = %q, %v; want empty", got, err)
	}
	meta := pick(devices, "Meta")
	egress = fakeEgressHost(t, meta, "Meta")
	egress.routing = routingFixture([]uint32{2022}, metaRoutes...)
	if got, err := egress.resolve("auto"); err != nil || got != "wlo1" {
		t.Fatalf("resolve(auto) with Meta up = %q, %v; want wlo1", got, err)
	}
}
