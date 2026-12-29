package mihomo

import (
	"slices"
	"strings"
	"testing"
)

func TestTUNRouteExcludesLeaveProxiedRangesToTheTUN(t *testing.T) {
	got := tunRouteExcludes([]string{
		"IP-CIDR,10.0.0.0/8,IOA-VM,no-resolve",
		"IP-CIDR,172.16.5.0/24,办公",
		"IP-CIDR,192.168.0.0/16,DIRECT",
		"SRC-IP-CIDR,169.254.0.0/16,办公",
		"MATCH,节点选择",
	})
	if slices.Contains(got, "10.0.0.0/8") {
		t.Fatalf("10.0.0.0/8 still excluded: %v", got)
	}
	for _, want := range []string{"192.168.0.0/16", "169.254.0.0/16", "172.16.0.0/22", "172.16.6.0/23", "172.24.0.0/13", "fc00::/7"} {
		if !slices.Contains(got, want) {
			t.Fatalf("%s missing from %v", want, got)
		}
	}
	for _, prefix := range got {
		if strings.HasPrefix(prefix, "172.16.5.") {
			t.Fatalf("172.16.5.0/24 still excluded: %v", got)
		}
	}
}

func TestTUNRouteExcludesWithoutRules(t *testing.T) {
	if got := tunRouteExcludes(nil); !slices.Equal(got, clientTUNRouteExcludes) {
		t.Fatalf("got %v", got)
	}
}

// Clash Verge runs its TUN without a sniffer, and a sniffer that rewrites a
// pure-IP destination to the sniffed host would also reroute connections the
// rules send DIRECT or to the Cloudflare tunnel edge; the client TUN keeps
// whatever the profile says and adds none.
func TestClientTUNLeavesTheSnifferToTheProfile(t *testing.T) {
	document := clientTestDocument()
	delete(document.Config, "sniffer")
	got, compiled := compileFresh(t, document)
	if sniffer, set := got["sniffer"]; set {
		t.Fatalf("sniffer = %v, want none added when the profile has none", sniffer)
	}
	validateWithMihomo(t, compiled.YAML)
	document = clientTestDocument()
	document.Config["sniffer"] = map[string]any{"enable": false}
	got, _ = compileFresh(t, document)
	if got["sniffer"].(map[string]any)["enable"] != false {
		t.Fatalf("profile sniffer overridden: %v", got["sniffer"])
	}
}
