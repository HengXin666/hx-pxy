package clientprofile

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSOCKS5UDPHeaderRoundTrip(t *testing.T) {
	for _, host := range []string{"stun.cloudflare.com", "1.2.3.4", "2001:db8::1"} {
		datagram := append(socks5UDPHeader(host, 3478), []byte("payload")...)
		got, err := socks5UDPPayload(datagram)
		if err != nil || string(got) != "payload" {
			t.Fatalf("%s: payload = %q, %v", host, got, err)
		}
	}
	if header := socks5UDPHeader("stun.cloudflare.com", 3478); header[3] != 3 || int(header[4]) != len("stun.cloudflare.com") {
		t.Fatalf("a name must go as a domain: % x", header)
	}
	if _, err := socks5UDPPayload([]byte{0, 0, 1, 1}); err == nil {
		t.Fatal("a fragment must be refused")
	}
}

// fakeSOCKS5STUN is a SOCKS5 server whose UDP relay answers every STUN
// request itself with mapped as the XOR-MAPPED-ADDRESS.
func fakeSOCKS5STUN(t *testing.T, mapped netip.Addr, refuse bool) string {
	t.Helper()
	control, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	relay, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { control.Close(); relay.Close() })
	go func() {
		for {
			connection, err := control.Accept()
			if err != nil {
				return
			}
			go func() {
				defer connection.Close()
				buffer := make([]byte, 10)
				_, _ = io.ReadFull(connection, buffer[:3])
				_, _ = connection.Write([]byte{5, 0})
				_, _ = io.ReadFull(connection, buffer)
				if refuse {
					_, _ = connection.Write([]byte{5, 7, 0, 1, 0, 0, 0, 0, 0, 0})
					return
				}
				port := relay.LocalAddr().(*net.UDPAddr).Port
				_, _ = connection.Write(binary.BigEndian.AppendUint16([]byte{5, 0, 0, 1, 0, 0, 0, 0}, uint16(port)))
				_, _ = io.Copy(io.Discard, connection)
			}()
		}
	}()
	go func() {
		packet := make([]byte, 1500)
		for {
			size, from, err := relay.ReadFrom(packet)
			if err != nil {
				return
			}
			payload, err := socks5UDPPayload(packet[:size])
			if err != nil || len(payload) < 20 {
				continue
			}
			answer := stunSuccess(payload[8:20], mapped, 50000)
			_, _ = relay.WriteTo(append(socks5UDPHeader("1.1.1.1", 3478), answer...), from)
		}
	}()
	return control.Addr().String()
}

func TestSOCKS5STUNReadsTheMappedAddress(t *testing.T) {
	proxy := fakeSOCKS5STUN(t, netip.MustParseAddr("203.0.113.9"), false)
	seen := ""
	exit := socks5STUN(context.Background(), proxy, "stun.cloudflare.com:3478", func(source string) { seen = source })
	if !exit.OK || exit.IP != "203.0.113.9" || seen == "" {
		t.Fatalf("exit = %+v, source %q", exit, seen)
	}
	refused := socks5STUN(context.Background(), fakeSOCKS5STUN(t, netip.MustParseAddr("203.0.113.9"), true), "stun.cloudflare.com:3478", nil)
	if refused.OK || !strings.Contains(refused.Error, "UDP ASSOCIATE refused") {
		t.Fatalf("refused = %+v", refused)
	}
}

func TestUDPVia(t *testing.T) {
	self := LeakExit{IP: "198.51.100.1", OK: true}
	tcp := LeakExit{IP: "203.0.113.9", OK: true}
	cases := []struct {
		name   string
		udp    LeakExit
		chains []string
		strict bool
		want   string
	}{
		{"node", LeakExit{IP: "203.0.113.9", OK: true}, []string{"日本01", "节点选择"}, false, UDPViaNode},
		{"skipped node goes direct", LeakExit{IP: "198.51.100.1", OK: true}, []string{"DIRECT"}, false, UDPViaDirect},
		{"real address without a chain", LeakExit{IP: "198.51.100.1", OK: true}, nil, false, UDPViaDirect},
		{"strict rejects", LeakExit{Error: "x"}, nil, true, UDPViaRejected},
		{"reject rule", LeakExit{Error: "x"}, []string{"REJECT"}, false, UDPViaRejected},
		{"no answer", LeakExit{Error: "x"}, []string{"日本01"}, false, UDPViaNone},
		{"no answer on DIRECT", LeakExit{Error: "x"}, []string{"DIRECT"}, false, UDPViaDirect},
		{"strict, no answer through the node", LeakExit{Error: "x"}, []string{"日本01", "节点选择"}, true, UDPViaNone},
	}
	for _, c := range cases {
		if got := udpVia(c.udp, tcp, self, c.chains, c.strict); got != c.want {
			t.Errorf("%s: udpVia = %s, want %s", c.name, got, c.want)
		}
	}
}

func protocolOf(t *testing.T, result LeakCheckResult, id string) LeakProtocol {
	t.Helper()
	for _, row := range result.Protocols {
		if row.ID == id {
			return row
		}
	}
	t.Fatalf("no %s row in %+v", id, result.Protocols)
	return LeakProtocol{}
}

func TestFoldProtocolsUDPFallsToDirect(t *testing.T) {
	facts := hxFacts()
	noUDP := false
	facts.exits.ProxyUDP = LeakExit{IP: "198.51.100.1", OK: true}
	facts.more.udpRule, facts.more.udpChains, facts.more.nodeUDP = "", []string{"DIRECT"}, &noUDP
	result := foldLeakCheck(facts)
	if finding := findingOf(t, result, LeakProxyUDP); finding.Severity != LeakLeak || !strings.Contains(finding.Detail, "日本01 不支持 UDP") {
		t.Fatalf("proxy_udp = %+v", finding)
	}
	udp := protocolOf(t, result, LeakProtoUDP)
	if udp.Severity != LeakLeak || udp.NodeUDP == nil || *udp.NodeUDP || strings.Join(udp.Chain, ",") != "DIRECT" {
		t.Fatalf("udp row = %+v", udp)
	}
	if quic := protocolOf(t, result, LeakProtoQUIC); quic.Severity != LeakLeak {
		t.Fatalf("quic row = %+v, want leak like udp", quic)
	}
	if tcp := protocolOf(t, result, LeakProtoTCP); tcp.Severity != LeakOK || strings.Join(tcp.Chain, ",") != "节点选择,日本01" {
		t.Fatalf("tcp row = %+v", tcp)
	}
}

// Other nodes without UDP are a risk, not a leak, while the node in use carries UDP (VM run in #189).
func TestFoldProtocolsNodeWithUDPDowngradesFallback(t *testing.T) {
	facts := hxFacts()
	withUDP := true
	facts.connections = facts.connections[1:] // no program UDP on DIRECT
	facts.more.nodeUDP = &withUDP
	result := foldLeakCheck(facts)
	if finding := findingOf(t, result, LeakUDPFallbackDirect); finding.Severity != LeakWarn || !strings.Contains(finding.Detail, "当前节点 日本01 支持 UDP") {
		t.Fatalf("udp_fallback_direct = %+v", finding)
	}
	if udp := protocolOf(t, result, LeakProtoUDP); udp.Severity != LeakWarn {
		t.Fatalf("udp row = %+v, want warn", udp)
	}
	facts.proxyChains, facts.exits.Proxy = nil, LeakExit{Error: "timeout"} // the TCP probe failed: the STUN chain names the node
	if chains := facts.nodeChains(); len(chains) == 0 || chains[0] != "日本01" {
		t.Fatalf("nodeChains = %v, want the STUN chain", chains)
	}
	if finding := findingOf(t, foldLeakCheck(facts), LeakUDPFallbackDirect); finding.Severity != LeakWarn {
		t.Fatalf("udp_fallback_direct without a TCP chain = %+v", finding)
	}
	facts.more.udpChains = []string{"DIRECT"}
	if chains := facts.nodeChains(); chains != nil {
		t.Fatalf("nodeChains = %v, want none for DIRECT", chains)
	}
	if static := severities(facts.static)[LeakUDPFallbackDirect]; static != LeakLeak {
		t.Fatalf("static audit changed to %s", static)
	}
}

func TestFoldProtocolsStrictRejects(t *testing.T) {
	facts := hxFacts()
	facts.strictActive = true
	facts.exits.ProxyUDP = LeakExit{Error: "STUN 经代理无应答"}
	facts.more.udpChains = nil
	result := foldLeakCheck(facts)
	if finding := findingOf(t, result, LeakProxyUDP); finding.Severity != LeakOK {
		t.Fatalf("proxy_udp = %+v, want ok (rejected)", finding)
	}
	if quic := protocolOf(t, result, LeakProtoQUIC); quic.Severity != LeakOK || !strings.Contains(quic.Detail, "回落") {
		t.Fatalf("quic row = %+v", quic)
	}
}

// Without a TUN the system proxy carries TCP only: a STUN answer that
// differs from the proxied exit is WebRTC showing the real address.
func TestFoldNoTUNWebRTCLeaks(t *testing.T) {
	facts := hxFacts()
	facts.owner = LeakOwnerNone
	facts.routeV4 = LeakRoute{Source: "192.168.1.5", Interface: "enp5s0"}
	facts.more.systemDNS = []string{"192.168.1.1"}
	result := foldLeakCheck(facts)
	if finding := findingOf(t, result, LeakUDPExit); finding.Severity != LeakLeak {
		t.Fatalf("udp_exit = %+v, want leak", finding)
	}
	if finding := findingOf(t, result, LeakDNSSystem); finding.Severity != LeakWarn || !strings.Contains(finding.Detail, "192.168.1.1") {
		t.Fatalf("dns_system = %+v", finding)
	}
	if quic := protocolOf(t, result, LeakProtoQUIC); quic.Severity != LeakOK {
		t.Fatalf("quic row = %+v, want ok (no QUIC through a system proxy)", quic)
	}
}

func TestFoldDoHDirectWarns(t *testing.T) {
	facts := hxFacts()
	facts.more.doh = []leakDoH{{Label: "Chrome DoH dns.google", Rule: "Match", Exit: "DIRECT"}, {Label: "DoT 1.1.1.1", Exit: "日本01"}}
	result := foldLeakCheck(facts)
	if finding := findingOf(t, result, LeakDoHRoute); finding.Severity != LeakWarn || !strings.Contains(finding.Detail, "dns.google") {
		t.Fatalf("doh_route = %+v", finding)
	}
	if row := protocolOf(t, result, LeakProtoDoH); row.Severity != LeakWarn || row.Exit != "DIRECT" {
		t.Fatalf("doh row = %+v", row)
	}
}

func TestResolvConfServers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "resolv.conf")
	content := "# x\nnameserver 192.168.1.1\nnameserver 192.168.1.1\noptions edns0\nnameserver 2001:db8::53\n"
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := resolvConfServers(path); !bytes.Equal([]byte(strings.Join(got, ",")), []byte("192.168.1.1,2001:db8::53")) {
		t.Fatalf("servers = %v", got)
	}
}

func TestMemberUDP(t *testing.T) {
	groups := []Group{{Name: "节点选择", All: []GroupMember{{Name: "日本01", UDP: true}, {Name: "香港02"}}}}
	if got := memberUDP(groups, []string{"香港02", "节点选择"}); got == nil || *got {
		t.Fatalf("香港02 udp = %v, want false", got)
	}
	if got := memberUDP(groups, []string{"DIRECT"}); got != nil {
		t.Fatalf("DIRECT udp = %v, want unknown", *got)
	}
}
