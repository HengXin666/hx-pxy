package procunit

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestFromCgroupNamesWebxServicesFirst(t *testing.T) {
	cases := []struct {
		cgroup                      string
		service, desktop, unit, raw string
	}{
		{"0::/user.slice/user-1000.slice/user@1000.service/app.slice/hxwebx-hark2api-1767225600.scope\n", "hark2api", "", "hxwebx-hark2api.scope", "hxwebx-hark2api-1767225600.scope"},
		{"0::/user.slice/user-1000.slice/user@1000.service/app.slice/hx-app-svc-pq-runner-a1b2c3.service\n", "pq-runner", "", "hx-app-svc-pq-runner-a1b2c3.service", ""},
		{"0::/user.slice/user-1000.slice/user@1000.service/app-hx.slice/hx-app-island.service\n", "island", "", "hx-app-island.service", ""},
		{"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-org.kde.konsole@0f3a.service\n", "", "org.kde.konsole", "app-org.kde.konsole.service", ""},
		{"0::/user.slice/user-1000.slice/user@1000.service/app.slice/app-firefox-4242.scope\n", "", "firefox", "app-firefox.scope", ""},
		{"0::/user.slice/user-1000.slice/user@1000.service/app.slice/hx-island.service\n", "", "", "hx-island.service", ""},
		{"0::/user.slice/user-1000.slice/session-2.scope\n", "", "", "", ""},
		{"12:name=systemd:/system.slice/docker-0123456789abcdef0123.scope\n0::/\n", "", "", "", ""},
		{"1:name=systemd:/system.slice/docker-0123456789abcdef0123.scope\n", "", "", "docker-0123456789ab.scope", ""},
	}
	for _, c := range cases {
		owner := FromCgroup(c.cgroup)
		if owner.Service != c.service || owner.Desktop != c.desktop || owner.Unit != c.unit || (c.raw != "" && owner.Raw != c.raw) {
			t.Errorf("%q -> %+v, want service %q desktop %q unit %q", c.cgroup, owner, c.service, c.desktop, c.unit)
		}
	}
}

func TestParseHexAddr(t *testing.T) {
	for raw, want := range map[string]string{
		"0100007F:1F90":                         "127.0.0.1:8080",
		"010012C6:D431":                         "198.18.0.1:54321",
		"0000000000000000FFFF00000100007F:0050": "127.0.0.1:80",
		"00000000000000000000000001000000:0016": "[::1]:22",
	} {
		got, ok := parseHexAddr(raw)
		if !ok || got.String() != want {
			t.Errorf("%s -> %s %v, want %s", raw, got, ok, want)
		}
	}
}

// A fake /proc: one webx process holding a socket from 127.0.0.1:41000; a LAN source is not local.
func TestResolverFindsTheHolderOfALocalSocket(t *testing.T) {
	root := t.TempDir()
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, path)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, path), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("net/tcp", "  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode\n"+
		"   0: 0100007F:A028 0100007F:1ED2 01 00000000:00000000 00:00000000 00000000  1000        0 98765 1 0000000000000000 20 4 30 10 -1\n")
	write("4242/cgroup", "0::/user.slice/user-1000.slice/user@1000.service/app.slice/hxwebx-hark2api-1767225600.scope\n")
	write("4242/comm", "python3\n")
	if err := os.MkdirAll(filepath.Join(root, "4242/fd"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("socket:[98765]", filepath.Join(root, "4242/fd/7")); err != nil {
		t.Fatal(err)
	}
	local := Socket{Network: "tcp", Source: netip.MustParseAddrPort("127.0.0.1:41000")}
	lan := Socket{Network: "tcp", Source: netip.MustParseAddrPort("192.168.1.20:41000")}
	owners := NewResolver(root).Owners([]Socket{local, lan})
	owner, ok := owners[local]
	if !ok || owner.PID != 4242 || owner.Service != "hark2api" || owner.Process != "python3" {
		t.Fatalf("owner = %+v (%v)", owner, ok)
	}
	if _, ok := owners[lan]; ok {
		t.Fatal("a LAN source matched a local socket")
	}
}

// The real kernel: this test's own connection resolves to this process.
func TestResolverOnLiveProc(t *testing.T) {
	if _, err := os.Stat("/proc/self/net/tcp"); err != nil {
		t.Skip("no /proc")
	}
	server, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	client, err := net.Dial("tcp", server.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	source := netip.MustParseAddrPort(client.LocalAddr().String())
	socket := Socket{Network: "tcp", Source: source}
	owner, ok := NewResolver("/proc").Owners([]Socket{socket})[socket]
	if !ok || owner.PID != os.Getpid() {
		t.Fatalf("owner = %+v (%v), want pid %s", owner, ok, strconv.Itoa(os.Getpid()))
	}
}
