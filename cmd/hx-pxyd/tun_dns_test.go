package main

import (
	"net"
	"net/netip"
	"slices"
	"testing"
)

func TestTUNDNSServersIsTheAddressAfterTheTUNs(t *testing.T) {
	ipnet := func(cidr string) *net.IPNet {
		ip, network, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatal(err)
		}
		network.IP = ip
		return network
	}
	got := tunDNSServers([]net.Addr{
		ipnet("fe80::1/64"),            // link-local: skipped
		ipnet("198.18.0.1/30"),         // Mihomo's default inet4-address
		ipnet("10.0.0.1/32"),           // no room: skipped, and only the first IPv4 counts
		ipnet("fdfe:dcba:9876::1/126"), // Mihomo's default inet6-address
	})
	want := []netip.Addr{netip.MustParseAddr("198.18.0.2"), netip.MustParseAddr("fdfe:dcba:9876::2")}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if got := tunDNSServers([]net.Addr{ipnet("10.0.0.1/32")}); len(got) != 0 {
		t.Fatalf("a /32 has no next address: %v", got)
	}
}

func TestTUNDNSNeedsOneDevice(t *testing.T) {
	if err := runTUNDNS(nil, nil); err == nil {
		t.Fatal("no device accepted")
	}
	if err := runTUNDNS([]string{"hx-pxy-no-such-device"}, nil); err == nil {
		t.Fatal("missing device accepted")
	}
}
