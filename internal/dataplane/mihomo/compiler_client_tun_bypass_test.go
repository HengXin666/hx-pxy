package mihomo

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func compileClientBypass(t *testing.T, document clientprofile.Document) (Compiled, map[string]any) {
	t.Helper()
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: document})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("Compile() error = %v", err)
	}
	return compiled, decodeDocument(t, compiled.YAML)
}

func testBypass() clientprofile.TUNBypass {
	return clientprofile.TUNBypass{
		Domains: []string{"wetype.weixin.qq.com"},
		CIDRs:   []string{"203.0.113.0/24", "10.0.0.0/8"},
		UIDs:    []int{1001, 65534},
	}
}

func TestClientTUNBypassCompilesIntoTheDocument(t *testing.T) {
	document := clientTestDocument()
	document.Config["dns"] = map[string]any{"enable": false, "enhanced-mode": "fake-ip", "fake-ip-filter": []any{"+.lan", "+.qq.com"}}
	document.TUNBypass = testBypass()
	compiled, out := compileClientBypass(t, document)

	rules := toStringList(out["rules"])
	if len(rules) < 2 || rules[0] != "DOMAIN-SUFFIX,wetype.weixin.qq.com,DIRECT" || rules[1] != clientProcessRule {
		t.Fatalf("rules = %v, want the bypass rule first", rules)
	}
	if len(compiled.ClientRuleSources) != len(rules) || compiled.ClientRuleSources[0] != clientprofile.SourceClient {
		t.Fatalf("rule sources = %v for %d rules", compiled.ClientRuleSources, len(rules))
	}
	dns := out["dns"].(map[string]any)
	if filter := toStringList(dns["fake-ip-filter"]); strings.Join(filter, "|") != "+.lan|+.qq.com|+.wetype.weixin.qq.com" {
		t.Fatalf("fake-ip-filter = %v", filter)
	}
	tun := out["tun"].(map[string]any)
	excludes := toStringList(tun["route-exclude-address"])
	tens := 0
	for _, prefix := range excludes {
		if prefix == "10.0.0.0/8" {
			tens++
		}
	}
	if !slices.Contains(excludes, "203.0.113.0/24") || tens > 1 {
		t.Fatalf("route-exclude-address = %v, want the bypass prefix once", excludes)
	}
	if uids := fmt.Sprint(tun["exclude-uid"]); uids != "[65534 1001]" {
		t.Fatalf("exclude-uid = %v", uids)
	}
	if !slices.Equal(compiled.TUNBypassDomains, []string{"wetype.weixin.qq.com"}) {
		t.Fatalf("compiled bypass domains = %v", compiled.TUNBypassDomains)
	}
	if profileDNS := document.Config["dns"].(map[string]any); len(listOf(profileDNS["fake-ip-filter"])) != 2 {
		t.Fatalf("the profile's own dns map was changed: %v", profileDNS)
	}
}

func TestClientTUNBypassFakeIPFilterModes(t *testing.T) {
	for mode, want := range map[string]string{
		"whitelist": "+.lan",
		"rule":      "DOMAIN-SUFFIX,wetype.weixin.qq.com,real-ip|+.lan",
	} {
		document := clientTestDocument()
		document.Config["dns"] = map[string]any{"enable": true, "fake-ip-filter-mode": mode, "fake-ip-filter": []any{"+.lan"}}
		document.TUNBypass = testBypass()
		_, out := compileClientBypass(t, document)
		if filter := toStringList(out["dns"].(map[string]any)["fake-ip-filter"]); strings.Join(filter, "|") != want {
			t.Errorf("%s: fake-ip-filter = %v, want %s", mode, filter, want)
		}
	}
}

func TestClientTUNBypassOnlyWithTUN(t *testing.T) {
	document := clientTestDocument()
	document.TUN = false
	document.TUNBypass = testBypass()
	compiled, out := compileClientBypass(t, document)
	if rules := toStringList(out["rules"]); rules[0] != clientProcessRule {
		t.Fatalf("rules = %v, want no bypass rule with TUN off", rules)
	}
	if dns, _ := out["dns"].(map[string]any); dns != nil && dns["fake-ip-filter"] != nil {
		t.Fatalf("dns = %v, want no bypass filter with TUN off", dns)
	}
	if len(compiled.TUNBypassDomains) != 0 {
		t.Fatalf("compiled bypass domains = %v with TUN off", compiled.TUNBypassDomains)
	}
}
