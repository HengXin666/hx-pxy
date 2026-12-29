package mihomo

import (
	"maps"
	"slices"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Strict mode (clientprofile/strict_mode.go) rewrites the client TUN, DNS
// and rules after every other client step, and only while TUN is on, so a
// document with strict mode off is byte for byte the one before it existed.

const (
	// strictUDPFallbackRule catches the UDP Mihomo skipped past every rule
	// whose policy cannot carry UDP: such a connection otherwise ends in
	// Mihomo's built-in DIRECT after the last rule (tunnel.go match), which
	// is how QUIC and STUN leave unproxied and WebRTC shows the real IP.
	// Only skipped connections ever reach a rule after the terminal MATCH.
	strictUDPFallbackRule = "NETWORK,UDP,REJECT"
	// strictIPv6BlockRule rejects IPv6 the TUN captured under IPv6Block.
	strictIPv6BlockRule = "IP-CIDR6,::/0,REJECT,no-resolve"
	// strictTUNInet6 is sing-tun's own default IPv6 TUN address: with it the
	// TUN routes IPv6 too instead of leaving it to the main table.
	strictTUNInet6 = "fdfe:dcba:9876::1/126"
)

// strictDNSFallbackServers serve proxy-server-nameserver when the profile
// names no resolver at all; respect-rules refuses to run without one.
var strictDNSFallbackServers = []string{"223.5.5.5", "119.29.29.29"}

// applyStrictMode rewrites the merged document for strict mode. The process
// rules of hx-pxyd and hxoad stay first and DIRECT, so the control plane's
// own dials and the remote workspace tunnel never change path.
/*
严格模式: TUN 下 UDP 兜底拒绝, IPv6 进 TUN, DNS 全劫持并按规则出站; 关时文档不变
.agents/notes/implemented/feature/2026-12-29-client-leak-check-strict-mode.md
*/
func applyStrictMode(document map[string]any, client clientprofile.Document, sources []string) []string {
	if !client.Strict.Active(client.TUN) {
		return sources
	}
	tun, ok := document["tun"].(map[string]any)
	if !ok {
		return sources
	}
	tun["strict-route"] = true
	tun["dns-hijack"] = appendMissing(stringList(tun["dns-hijack"]), []string{"tcp://any:53"})
	if len(stringList(tun["inet6-address"])) == 0 {
		tun["inet6-address"] = []string{strictTUNInet6}
	}
	ipv6 := client.Strict.IPv6 == clientprofile.IPv6Proxy
	document["ipv6"] = ipv6
	document["dns"] = strictDNS(document["dns"], ipv6)
	rules, sources := slices.Clone(clientRules(document)), slices.Clone(sources)
	if !ipv6 {
		at := strictRuleInsertAt(rules)
		rules = slices.Insert(rules, at, strictIPv6BlockRule)
		sources = slices.Insert(sources, min(at, len(sources)), clientprofile.SourceClient)
	}
	document["rules"] = append(rules, strictUDPFallbackRule)
	return append(sources, clientprofile.SourceClient)
}

// strictDNS turns on respect-rules, so the upstream resolvers are dialed the
// way the rules say instead of directly from the NIC.
func strictDNS(current any, ipv6 bool) map[string]any {
	dns, _ := current.(map[string]any)
	dns = maps.Clone(dns)
	if dns == nil {
		dns = map[string]any{}
	}
	dns["enable"] = true
	dns["respect-rules"] = true
	dns["ipv6"] = ipv6
	if len(stringList(dns["proxy-server-nameserver"])) == 0 {
		servers := stringList(dns["default-nameserver"])
		if len(servers) == 0 {
			servers = stringList(dns["nameserver"])
		}
		if len(servers) == 0 {
			servers = slices.Clone(strictDNSFallbackServers)
		}
		dns["proxy-server-nameserver"] = servers
	}
	return dns
}

// strictRuleInsertAt is the index right after the hxoad process rule, or 0.
func strictRuleInsertAt(rules []string) int {
	if index := slices.Index(rules, clientTunnelRule); index >= 0 {
		return index + 1
	}
	return 0
}
