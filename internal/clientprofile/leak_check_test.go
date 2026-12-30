package clientprofile

import (
	"encoding/binary"
	"net/netip"
	"strings"
	"testing"
)

func stunSuccess(transaction []byte, addr netip.Addr, port uint16) []byte {
	value := []byte{0, 0x01}
	if addr.Is6() {
		value[1] = 0x02
	}
	value = binary.BigEndian.AppendUint16(value, port^uint16(stunMagicCookie>>16))
	key := binary.BigEndian.AppendUint32(nil, stunMagicCookie)
	key = append(key, transaction...)
	for index, b := range addr.AsSlice() {
		value = append(value, b^key[index%len(key)])
	}
	attribute := binary.BigEndian.AppendUint16(nil, 0x0020)
	attribute = binary.BigEndian.AppendUint16(attribute, uint16(len(value)))
	attribute = append(attribute, value...)
	message := binary.BigEndian.AppendUint16(nil, 0x0101)
	message = binary.BigEndian.AppendUint16(message, uint16(len(attribute)))
	message = binary.BigEndian.AppendUint32(message, stunMagicCookie)
	message = append(message, transaction...)
	return append(message, attribute...)
}

func TestSTUNRoundTrip(t *testing.T) {
	request, transaction := stunBindingRequest()
	if len(request) != 20 || binary.BigEndian.Uint16(request) != 0x0001 || binary.BigEndian.Uint32(request[4:]) != stunMagicCookie {
		t.Fatalf("request = %x, want a binding request", request)
	}
	for _, want := range []string{"203.0.113.7", "2001:db8::42"} {
		addr := netip.MustParseAddr(want)
		got, err := parseSTUNResponse(stunSuccess(transaction, addr, 54321), transaction)
		if err != nil || got != addr {
			t.Fatalf("parseSTUNResponse(%s) = %v, %v", want, got, err)
		}
	}
	other := append([]byte{}, transaction...)
	other[0] ^= 0xff
	if _, err := parseSTUNResponse(stunSuccess(other, netip.MustParseAddr("203.0.113.7"), 1), transaction); err == nil {
		t.Fatal("an answer to another transaction was accepted")
	}
}

func TestParseTrace(t *testing.T) {
	exit, err := parseTrace([]byte("fl=1\nip=203.0.113.9\nts=1\nloc=jp\n"))
	if err != nil || exit.IP != "203.0.113.9" || exit.Location != "JP" || !exit.OK {
		t.Fatalf("parseTrace() = %+v, %v", exit, err)
	}
	if _, err := parseTrace([]byte("<html>")); err == nil {
		t.Fatal("a page without ip= parsed")
	}
}

func TestZoneCountry(t *testing.T) {
	table := []byte("# comment\nCN\t+3114+12128\tAsia/Shanghai\nJP\t+353916+1394441\tAsia/Tokyo\nCH,DE,LI\t+4723+00832\tEurope/Zurich\n")
	if got := zoneCountry(table, "Asia/Shanghai"); got != "CN" {
		t.Fatalf("zoneCountry(Asia/Shanghai) = %q", got)
	}
	if got := zoneCountry(table, "Europe/Zurich"); got != "CH" {
		t.Fatalf("zoneCountry(Europe/Zurich) = %q", got)
	}
}

func findingOf(t *testing.T, result LeakCheckResult, id string) LeakFinding {
	t.Helper()
	for _, finding := range result.Findings {
		if finding.ID == id {
			return finding
		}
	}
	t.Fatalf("no %s finding in %+v", id, result.Findings)
	return LeakFinding{}
}

func hxFacts() leakFacts {
	return leakFacts{
		owner:  LeakOwnerHX,
		static: auditLeaks(leakTestDocument()),
		exits: LeakExits{
			Self:     LeakExit{IP: "198.51.100.1", Location: "CN", OK: true},
			SelfUDP:  LeakExit{IP: "198.51.100.1", OK: true},
			Proxy:    LeakExit{IP: "203.0.113.9", Location: "JP", OK: true},
			ProxyUDP: LeakExit{IP: "203.0.113.9", OK: true},
		},
		more:        leakMoreFacts{udpRule: "Match", udpChains: []string{"日本01", "节点选择"}},
		proxyRule:   "DomainSuffix claude.ai",
		proxyChains: []string{"日本01", "节点选择"},
		routeV4:     LeakRoute{Source: "198.18.0.1", Interface: "hx-pxy-tun"},
		routeV6:     LeakRoute{Source: "2001:db8::5", Interface: "enp5s0"},
		locale:      LeakLocale{TimeZone: "Asia/Shanghai", Country: "CN", Language: "zh_CN.UTF-8"},
		connections: []Connection{
			{Process: "chrome", Network: "udp", Chains: []string{"DIRECT"}},
			{Process: "chrome", Network: "tcp", Chains: []string{"日本01", "节点选择"}, Rule: "DomainSuffix"},
			{Process: "hxoad", Network: "udp", Chains: []string{"DIRECT"}},
		},
	}
}

func TestFoldFindsLiveLeaks(t *testing.T) {
	result := foldLeakCheck(hxFacts())
	if !result.Leaking {
		t.Fatal("leaking = false")
	}
	if finding := findingOf(t, result, LeakRouteV6); finding.Severity != LeakLeak {
		t.Fatalf("route_v6 = %+v, want leak (IPv6 on the NIC)", finding)
	}
	if finding := findingOf(t, result, LeakRouteV4); finding.Severity != LeakOK {
		t.Fatalf("route_v4 = %+v, want ok (into the TUN)", finding)
	}
	if finding := findingOf(t, result, LeakProcessesUDP); finding.Severity != LeakLeak || !strings.Contains(finding.Detail, "chrome") || strings.Contains(finding.Detail, "hxoad") {
		t.Fatalf("process_udp_direct = %+v, want chrome only", finding)
	}
	if finding := findingOf(t, result, LeakTimeZone); finding.Severity != LeakWarn {
		t.Fatalf("timezone = %+v, want warn (CN zone, JP exit)", finding)
	}
	if finding := findingOf(t, result, LeakProxyExit); finding.Severity != LeakOK || !strings.Contains(finding.Detail, "节点选择 → 日本01") {
		t.Fatalf("proxy_exit = %+v", finding)
	}
	labels := []string{}
	for _, hop := range result.Path {
		labels = append(labels, hop.Label+":"+hop.Severity)
	}
	if got := strings.Join(labels, "|"); got != "程序:leak|hx-pxy TUN:leak|DomainSuffix claude.ai:leak|节点选择:ok|日本01:ok|203.0.113.9 (JP):ok" {
		t.Fatalf("path = %s", got)
	}
}

func TestFoldProxyExitSameAsDirect(t *testing.T) {
	facts := hxFacts()
	facts.exits.Proxy = LeakExit{IP: "198.51.100.1", Location: "CN", OK: true}
	facts.proxyChains = []string{"DIRECT"}
	if finding := findingOf(t, foldLeakCheck(facts), LeakProxyExit); finding.Severity != LeakLeak {
		t.Fatalf("proxy_exit = %+v, want leak", finding)
	}
}

// Under Clash Verge's TUN the check reports Clash's path and drops the
// findings that only hx-pxy's own document could answer.
func TestFoldForeignTUN(t *testing.T) {
	facts := hxFacts()
	facts.owner = LeakOwnerForeign
	facts.static = foreignAudit(facts.static, []string{"Meta"})
	facts.exits.Proxy = LeakExit{Skipped: true, Error: "x"}
	facts.exits.Self = LeakExit{IP: "203.0.113.9", Location: "JP", OK: true}
	facts.exits.SelfUDP = LeakExit{IP: "198.51.100.1", OK: true}
	facts.routeV4 = LeakRoute{Source: "198.18.0.1", Interface: "Meta"}
	facts.connections = nil
	result := foldLeakCheck(facts)
	if finding := findingOf(t, result, LeakUDPExit); finding.Severity != LeakLeak {
		t.Fatalf("udp_exit = %+v, want leak (STUN differs from TCP)", finding)
	}
	if finding := findingOf(t, result, LeakTUNOff); finding.Severity != LeakOK || !strings.Contains(finding.Detail, "Meta") {
		t.Fatalf("tun_off = %+v, want the foreign TUN named", finding)
	}
	for _, finding := range result.Findings {
		if finding.ID == LeakUDPFallbackDirect || finding.ID == LeakProcessesUDP {
			t.Fatalf("%s reported under a foreign TUN", finding.ID)
		}
	}
	if result.Path[1].Label != "其他客户端的 TUN" || result.Path[5].Label != "203.0.113.9 (JP)" {
		t.Fatalf("path = %+v", result.Path)
	}
}

// UDP that hit the profile's own MATCH,DIRECT is the user's rule, not a
// silent fallback: a warning, not a leak.
func TestFoldUDPByMatchDirectWarns(t *testing.T) {
	facts := hxFacts()
	facts.connections[0].Rule = "Match"
	if finding := findingOf(t, foldLeakCheck(facts), LeakProcessesUDP); finding.Severity != LeakWarn {
		t.Fatalf("process_udp_direct = %+v, want warn", finding)
	}
}
