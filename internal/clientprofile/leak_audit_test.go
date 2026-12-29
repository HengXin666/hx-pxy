package clientprofile

import "testing"

func leakTestDocument() Document {
	return Document{
		TUN: true,
		Config: map[string]any{
			"proxies": []any{
				map[string]any{"name": "香港01", "type": "vmess"},
				map[string]any{"name": "日本01", "type": "trojan", "udp": true},
				map[string]any{"name": "美国01", "type": "hysteria2"},
			},
			"dns":   map[string]any{"enable": true, "nameserver": []any{"223.5.5.5"}},
			"tun":   map[string]any{"dns-hijack": []any{"any:53"}},
			"rules": []any{"DOMAIN-SUFFIX,claude.ai,节点选择", "MATCH,DIRECT"},
		},
	}
}

func severities(findings []LeakFinding) map[string]string {
	out := make(map[string]string, len(findings))
	for _, finding := range findings {
		out[finding.ID] = finding.Severity
	}
	return out
}

func TestAuditFindsTheTUNLeaks(t *testing.T) {
	got := severities(auditLeaks(leakTestDocument()))
	want := map[string]string{
		LeakTUNOff: LeakOK, LeakUDPFallbackDirect: LeakLeak, LeakIPv6Bypass: LeakLeak,
		LeakDNSUpstreamDirect: LeakWarn, LeakDNSTCPUnhijacked: LeakWarn, LeakMatchDirect: LeakWarn,
	}
	for id, severity := range want {
		if got[id] != severity {
			t.Errorf("%s = %q, want %q (all: %v)", id, got[id], severity, got)
		}
	}
}

func TestAuditStrictModeClosesTheLeaks(t *testing.T) {
	document := leakTestDocument()
	document.Strict = StrictMode{Enabled: true, IPv6: IPv6Block}
	got := severities(auditLeaks(document))
	for _, id := range []string{LeakUDPFallbackDirect, LeakIPv6Bypass, LeakDNSUpstreamDirect, LeakDNSTCPUnhijacked} {
		if got[id] != LeakOK {
			t.Errorf("%s = %q under strict mode, want ok", id, got[id])
		}
	}
	// Strict mode leaves the profile's own MATCH alone.
	if got[LeakMatchDirect] != LeakWarn {
		t.Errorf("match_direct = %q, want warn", got[LeakMatchDirect])
	}
}

func TestAuditProfileThatAlreadyCovers(t *testing.T) {
	document := leakTestDocument()
	document.Config["proxies"] = []any{map[string]any{"name": "香港01", "type": "vmess", "udp": true}}
	document.Config["tun"] = map[string]any{"dns-hijack": []any{"any:53", "tcp://any:53"}, "inet6-address": []any{"fdfe::1/126"}}
	document.Config["dns"] = map[string]any{"respect-rules": true}
	document.Config["rules"] = []any{"MATCH,节点选择"}
	got := severities(auditLeaks(document))
	want := map[string]string{
		LeakUDPFallbackDirect: LeakWarn, LeakIPv6Bypass: LeakOK, LeakDNSUpstreamDirect: LeakOK,
		LeakDNSTCPUnhijacked: LeakOK, LeakMatchDirect: LeakOK,
	}
	for id, severity := range want {
		if got[id] != severity {
			t.Errorf("%s = %q, want %q", id, got[id], severity)
		}
	}
}

func TestAuditWithoutTUN(t *testing.T) {
	document := leakTestDocument()
	document.TUN = false
	document.Strict = StrictMode{Enabled: true}
	got := severities(auditLeaks(document))
	if got[LeakTUNOff] != LeakWarn || got[LeakUDPFallbackDirect] != LeakOK || got[LeakDNSUpstreamDirect] != LeakWarn {
		t.Fatalf("findings = %v, want TUN off warned and strict mode inactive", got)
	}
}

func TestParseStrictMode(t *testing.T) {
	if mode, err := ParseStrictMode(StrictMode{Enabled: true}); err != nil || mode.IPv6 != IPv6Block {
		t.Fatalf("ParseStrictMode() = %v, %v, want block by default", mode, err)
	}
	if _, err := ParseStrictMode(StrictMode{IPv6: "maybe"}); err == nil {
		t.Fatal("ParseStrictMode(maybe) = nil error")
	}
}
