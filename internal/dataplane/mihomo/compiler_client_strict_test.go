package mihomo

import (
	"bytes"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Strict mode off (or on with the TUN off) compiles the same bytes as a
// document from before strict mode existed (#158's defaults), so hxoad and
// everything else keep their paths.
func TestStrictModeOffKeepsTheDocument(t *testing.T) {
	_, base := compileFresh(t, clientTestDocument())
	off := clientTestDocument()
	off.Strict = clientprofile.StrictMode{IPv6: clientprofile.IPv6Proxy}
	if _, compiled := compileFresh(t, off); !bytes.Equal(compiled.YAML, base.YAML) {
		t.Fatalf("strict mode off changed the document\n%s\nwant\n%s", compiled.YAML, base.YAML)
	}
	noTUN := clientTestDocument()
	noTUN.TUN = false
	_, plain := compileFresh(t, noTUN)
	noTUN.Strict = clientprofile.StrictMode{Enabled: true, IPv6: clientprofile.IPv6Block}
	if _, strict := compileFresh(t, noTUN); !bytes.Equal(strict.YAML, plain.YAML) {
		t.Fatalf("strict mode without TUN changed the document\n%s", strict.YAML)
	}
}

func TestStrictModeClosesTheTUNLeaks(t *testing.T) {
	document := clientTestDocument()
	document.Strict = clientprofile.StrictMode{Enabled: true, IPv6: clientprofile.IPv6Block}
	got, compiled := compileFresh(t, document)
	tun := got["tun"].(map[string]any)
	if tun["strict-route"] != true {
		t.Fatalf("strict-route = %v, want true", tun["strict-route"])
	}
	if hijack := toStringList(tun["dns-hijack"]); !slices.Contains(hijack, "any:53") || !slices.Contains(hijack, "tcp://any:53") {
		t.Fatalf("dns-hijack = %v, want UDP and TCP 53", hijack)
	}
	if inet6 := toStringList(tun["inet6-address"]); len(inet6) != 1 || inet6[0] != strictTUNInet6 {
		t.Fatalf("inet6-address = %v, want the TUN to capture IPv6", inet6)
	}
	if got["ipv6"] != false {
		t.Fatalf("ipv6 = %v, want false under block", got["ipv6"])
	}
	dns := got["dns"].(map[string]any)
	if dns["enable"] != true || dns["respect-rules"] != true || len(toStringList(dns["proxy-server-nameserver"])) == 0 {
		t.Fatalf("dns = %v, want respect-rules with a proxy-server-nameserver", dns)
	}
	rules := toStringList(got["rules"])
	assertStrictRules(t, rules, compiled.ClientRuleSources)
	if rules[0] != clientProcessRule || rules[1] != clientTunnelRule || rules[2] != strictIPv6BlockRule {
		t.Fatalf("rules start %v, want hx-pxyd and hxoad DIRECT first, then the IPv6 block", rules[:3])
	}
	validateWithMihomo(t, compiled.YAML)
}

func TestStrictModeProxiesIPv6(t *testing.T) {
	document := clientTestDocument()
	document.Config["dns"] = map[string]any{"enable": true, "nameserver": []any{"https://1.1.1.1/dns-query"}}
	document.Strict = clientprofile.StrictMode{Enabled: true, IPv6: clientprofile.IPv6Proxy}
	got, compiled := compileFresh(t, document)
	rules := toStringList(got["rules"])
	if got["ipv6"] != true || slices.Contains(rules, strictIPv6BlockRule) {
		t.Fatalf("ipv6 = %v, rules = %v, want IPv6 through the rules", got["ipv6"], rules)
	}
	dns := got["dns"].(map[string]any)
	if servers := toStringList(dns["proxy-server-nameserver"]); len(servers) != 1 || servers[0] != "https://1.1.1.1/dns-query" {
		t.Fatalf("proxy-server-nameserver = %v, want the profile's nameserver", servers)
	}
	assertStrictRules(t, rules, compiled.ClientRuleSources)
	validateWithMihomo(t, compiled.YAML)
}

// assertStrictRules: the UDP fallback reject is the last rule, right after
// the terminal MATCH, and every rule still has its source.
func assertStrictRules(t *testing.T, rules, sources []string) {
	t.Helper()
	if len(rules) < 2 || rules[len(rules)-1] != strictUDPFallbackRule || !isTerminalRule(rules[len(rules)-2]) {
		t.Fatalf("rules end %v, want MATCH then the UDP fallback reject", rules[max(0, len(rules)-2):])
	}
	if len(sources) != len(rules) {
		t.Fatalf("%d sources for %d rules", len(sources), len(rules))
	}
}
