package mihomo

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The socket measured on the user's machine: wxv-ime-voice dialed
// 101.91.29.17:443 from the TUN address, which Mihomo's DNS never returned.
const procNetTCPFixture = `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 12345 1 0000000000000000 100 0 0 10 0
   1: 010012C6:E8DC 111D5B65:01BB 01 00000000:00000000 00:00000000 00000000  1000        0 23456 1 0000000000000000 20 4 30 10 -1
   2: BD05A8C0:8F0A B5136071:01BB 01 00000000:00000000 00:00000000 00000000  1000        0 34567 1 0000000000000000 20 4 30 10 -1
   garbage line
`

const procNetTCP6Fixture = `  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 0000000000000000FFFF0000010012C6:D431 0000000000000000FFFF0000111D5B65:01BB 01 00000000:00000000 00:00000000 00000000  1000        0 45678 1 0000000000000000 20 4 30 10 -1
   1: BADCFEFD000076980000000001000000:C350 B80D0120000000000000000020000000:01BB 01 00000000:00000000 00:00000000 00000000  1000        0 56789 1 0000000000000000 20 4 30 10 -1
`

func TestParseProcNetTCPDecodesLittleEndianWords(t *testing.T) {
	sockets, err := parseProcNetTCP(strings.NewReader(procNetTCPFixture))
	if err != nil {
		t.Fatal(err)
	}
	want := map[netip.AddrPort]netip.AddrPort{
		netip.MustParseAddrPort("198.18.0.1:59612"):    netip.MustParseAddrPort("101.91.29.17:443"),
		netip.MustParseAddrPort("192.168.5.189:36618"): netip.MustParseAddrPort("113.96.19.181:443"),
	}
	if len(sockets) != len(want) {
		t.Fatalf("sockets = %v, want %v (listener without remote end skipped)", sockets, want)
	}
	for local, remote := range want {
		if sockets[local] != remote {
			t.Fatalf("sockets[%s] = %s, want %s", local, sockets[local], remote)
		}
	}
}

func TestParseProcNetTCP6DecodesFourWordsAndUnmaps(t *testing.T) {
	sockets, err := parseProcNetTCP(strings.NewReader(procNetTCP6Fixture))
	if err != nil {
		t.Fatal(err)
	}
	if got := sockets[netip.MustParseAddrPort("198.18.0.1:54321")]; got != netip.MustParseAddrPort("101.91.29.17:443") {
		t.Fatalf("mapped socket remote = %s", got)
	}
	if got := sockets[netip.MustParseAddrPort("[fdfe:dcba:9876::1]:50000")]; got != netip.MustParseAddrPort("[2001:db8::20]:443") {
		t.Fatalf("v6 socket remote = %s", got)
	}
}

// The /connections entry measured alongside the socket: the sniffer set the
// host and cleared destinationIP.
const connectionsFixture = `{"connections":[
 {"id":"a","metadata":{"network":"tcp","type":"Tun","sourceIP":"198.18.0.1","destinationIP":"","sourcePort":"59612","destinationPort":"443","host":"wetype.weixin.qq.com","sniffHost":"wetype.weixin.qq.com"},"rule":"DomainSuffix","rulePayload":"wetype.weixin.qq.com","chains":["DIRECT"]},
 {"id":"b","metadata":{"network":"tcp","sourceIP":"198.18.0.1","destinationIP":"203.0.113.7","sourcePort":"40000","host":"","sniffHost":"api.WeType.weixin.qq.com."}},
 {"id":"c","metadata":{"network":"tcp","sourceIP":"198.18.0.1","destinationIP":"198.18.0.9","sourcePort":"40001","host":"wetype.weixin.qq.com"}},
 {"id":"d","metadata":{"network":"tcp","sourceIP":"198.18.0.1","destinationIP":"203.0.113.8","sourcePort":"40002","host":"notwetype.weixin.qq.com"}},
 {"id":"e","metadata":{"network":"udp","sourceIP":"198.18.0.1","destinationIP":"","sourcePort":"59612","host":"wetype.weixin.qq.com"}}
]}`

func decodeConnectionsFixture(t *testing.T) []bypassConnection {
	t.Helper()
	var answer struct {
		Connections []bypassConnection `json:"connections"`
	}
	if err := json.Unmarshal([]byte(connectionsFixture), &answer); err != nil {
		t.Fatal(err)
	}
	return answer.Connections
}

func TestBypassConnectionAddrsUsesSocketTableAndRealDestination(t *testing.T) {
	connections := decodeConnectionsFixture(t)
	if !needsSocketTable(connections, []string{wetype}) {
		t.Fatal("needsSocketTable = false for a matching connection without destinationIP")
	}
	sockets, _ := parseProcNetTCP(strings.NewReader(procNetTCPFixture))
	got := bypassConnectionAddrs(connections, []string{wetype, "other.example"}, sockets)
	addrs := make([]string, 0, len(got[wetype]))
	for _, addr := range got[wetype] {
		addrs = append(addrs, addr.String())
	}
	slices.Sort(addrs)
	// a: socket remote; b: sniffed subdomain, real destinationIP; c: fake-ip
	// destination and no socket; d: not under the suffix; e: udp, no socket.
	if want := []string{"101.91.29.17", "203.0.113.7"}; !slices.Equal(addrs, want) {
		t.Fatalf("addrs = %v, want %v", addrs, want)
	}
	if len(got["other.example"]) != 0 {
		t.Fatalf("other.example = %v, want none", got["other.example"])
	}
}

func TestNeedsSocketTableFalseWithoutMatches(t *testing.T) {
	if needsSocketTable(decodeConnectionsFixture(t), []string{"other.example"}) {
		t.Fatal("needsSocketTable = true without a matching connection")
	}
}

func TestReadProcNetTCPToleratesMissingTable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tcp")
	if err := os.WriteFile(path, []byte(procNetTCPFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	sockets := readProcNetTCP([]string{filepath.Join(dir, "missing"), path})
	if sockets[netip.MustParseAddrPort("198.18.0.1:59612")] != netip.MustParseAddrPort("101.91.29.17:443") {
		t.Fatalf("sockets = %v", sockets)
	}
}

func TestTUNBypassKeeperAddsLearnedConnectionAddresses(t *testing.T) {
	table := &fakeRuleTable{}
	dns := &fakeDNS{answers: map[string][]string{wetype: {"113.96.19.181"}}}
	clock := &bypassClock{now: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)}
	keeper := newTestKeeper(t, table, dns, filepath.Join(t.TempDir(), tunBypassStateFile), clock)
	learned := []string{"101.91.29.17", "198.18.0.5"}
	keeper.learn = func(_ context.Context, domains []string) map[string][]netip.Addr {
		out := map[string][]netip.Addr{}
		for _, value := range learned {
			out[wetype] = append(out[wetype], netip.MustParseAddr(value))
		}
		return out
	}
	if reason := keeper.step(context.Background(), []string{wetype}); reason != "" {
		t.Fatalf("reason = %q", reason)
	}
	if got, want := table.ourDsts(), []string{"101.91.29.17/32", "113.96.19.181/32"}; !slices.Equal(got, want) {
		t.Fatalf("rules = %v, want %v (fake-ip learned address skipped)", got, want)
	}
	// The connection closes; the learned address stays within retention and
	// goes after it, like a DNS answer.
	learned = nil
	clock.now = clock.now.Add(time.Hour)
	keeper.step(context.Background(), []string{wetype})
	if got := table.ourDsts(); !slices.Contains(got, "101.91.29.17/32") {
		t.Fatalf("rules = %v, learned address dropped before retention", got)
	}
	clock.now = clock.now.Add(tunBypassRetention)
	keeper.step(context.Background(), []string{wetype})
	if got := table.ourDsts(); slices.Contains(got, "101.91.29.17/32") {
		t.Fatalf("rules = %v, learned address kept past retention", got)
	}
}
