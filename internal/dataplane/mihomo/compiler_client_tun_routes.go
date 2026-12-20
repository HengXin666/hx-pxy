package mihomo

import (
	"net/netip"
	"slices"
	"strings"
)

// The client TUN keeps private ranges off its routes so the LAN, Docker and
// local VMs stay reachable, except where a rule sends such a range to a proxy
// (an office network behind a VM, say): those addresses have to enter the
// TUN or the rule never sees them.

// clientTUNRouteExcludes are the ranges the client TUN leaves to the system routes.
var clientTUNRouteExcludes = []string{
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "169.254.0.0/16",
	"fc00::/7", "fe80::/10", "::1/128",
}

// tunRouteExcludes returns clientTUNRouteExcludes minus every IP-CIDR /
// IP-CIDR6 rule prefix whose target is not DIRECT.
/*
客户端 TUN 只把没被规则送去代理的私有网段留给系统路由
.agents/notes/implemented/feature/2026-12-19-client-tun-routed-private.md
*/
func tunRouteExcludes(rules []string) []string {
	var routed []netip.Prefix
	for _, rule := range rules {
		fields := strings.Split(rule, ",")
		if len(fields) < 3 {
			continue
		}
		kind := strings.ToUpper(strings.TrimSpace(fields[0]))
		if kind != "IP-CIDR" && kind != "IP-CIDR6" {
			continue
		}
		target := strings.ToUpper(strings.TrimSpace(fields[2]))
		if target == "DIRECT" {
			continue
		}
		if prefix, err := netip.ParsePrefix(strings.TrimSpace(fields[1])); err == nil {
			routed = append(routed, prefix.Masked())
		}
	}
	out := make([]string, 0, len(clientTUNRouteExcludes))
	for _, raw := range clientTUNRouteExcludes {
		parts := []netip.Prefix{netip.MustParsePrefix(raw)}
		for _, cut := range routed {
			next := parts[:0:0]
			for _, part := range parts {
				next = append(next, subtractPrefix(part, cut)...)
			}
			parts = next
		}
		for _, part := range parts {
			out = append(out, part.String())
		}
	}
	return out
}

// subtractPrefix returns base without cut, as the fewest prefixes.
func subtractPrefix(base, cut netip.Prefix) []netip.Prefix {
	if base.Addr().Is4() != cut.Addr().Is4() || !base.Overlaps(cut) {
		return []netip.Prefix{base}
	}
	if cut.Bits() <= base.Bits() {
		return nil
	}
	low, high := splitPrefix(base)
	return append(subtractPrefix(low, cut), subtractPrefix(high, cut)...)
}

// splitPrefix halves a prefix.
func splitPrefix(prefix netip.Prefix) (netip.Prefix, netip.Prefix) {
	bits := prefix.Bits() + 1
	low := netip.PrefixFrom(prefix.Addr(), bits)
	bytes := prefix.Addr().AsSlice()
	index := (bits - 1) / 8
	bytes[index] |= 1 << (7 - uint((bits-1)%8))
	highAddr, _ := netip.AddrFromSlice(bytes)
	return low, netip.PrefixFrom(highAddr, bits)
}

func clientRules(document map[string]any) []string {
	rules, _ := document["rules"].([]string)
	return rules
}

// clientTUNSniffer is the sniffer the client TUN turns on when the profile
// has none: the sniffed host feeds the rules and replaces the destination.
func clientTUNSniffer() map[string]any {
	return map[string]any{
		"enable": true, "force-dns-mapping": true, "parse-pure-ip": true, "override-destination": true,
		"sniff": map[string]any{
			"HTTP": map[string]any{"ports": []any{80, "8080-8880"}},
			"TLS":  map[string]any{"ports": []any{443, 8443}},
			"QUIC": map[string]any{"ports": []any{443, 8443}},
		},
	}
}

// excludeCoexistingTUNRoutes keeps the networks of a coexisting TUN (a
// tailnet, an office VPN) off the client TUN routes, so they keep reaching
// that TUN whatever the rule order between the two.
func excludeCoexistingTUNRoutes(document map[string]any, routes []netip.Prefix) {
	tun, ok := document["tun"].(map[string]any)
	if !ok || len(routes) == 0 {
		return
	}
	extra := make([]string, 0, len(routes))
	for _, route := range routes {
		extra = append(extra, route.String())
	}
	excludes, _ := tun["route-exclude-address"].([]string)
	tun["route-exclude-address"] = appendMissing(slices.Clone(excludes), extra)
}
