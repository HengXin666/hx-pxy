package clientprofile

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const topologyProfile = `proxies:
  - {name: us1, type: socks5, server: 127.0.0.1, port: 1}
  - {name: us2, type: socks5, server: 127.0.0.1, port: 2}
  - {name: jp1, type: socks5, server: 127.0.0.1, port: 3}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [us1, jp1]}
  - {name: AI, type: select, proxies: [us1, us2]}
rules:
  - DOMAIN-SUFFIX,openai.com,AI
  - AND,((NETWORK,UDP),(DST-PORT,443)),REJECT
  - IP-CIDR,10.0.0.0/8,DIRECT,no-resolve
  - DOMAIN,jp.example,jp1
  - RULE-SET,ads,REJECT
  - MATCH,节点选择
`

func activeTopologyProfile(t *testing.T, service *Service) ProfileView {
	t.Helper()
	view := createLocal(t, service, "topo", topologyProfile)
	if err := service.ActivateProfile(context.Background(), view.ID, nil); err != nil {
		t.Fatal(err)
	}
	return view
}

func TestRuleParts(t *testing.T) {
	for text, want := range map[string]RuleParts{
		"DOMAIN-SUFFIX,openai.com,AI":               {Type: "DOMAIN-SUFFIX", Payload: "openai.com", Target: "AI", Key: "DOMAIN-SUFFIX,openai.com"},
		"IP-CIDR, 10.0.0.0/8, DIRECT, no-resolve":   {Type: "IP-CIDR", Payload: "10.0.0.0/8", Target: "DIRECT", Key: "IP-CIDR,10.0.0.0/8,no-resolve"},
		"AND,((NETWORK,UDP),(DST-PORT,443)),REJECT": {Type: "AND", Payload: "((NETWORK,UDP),(DST-PORT,443))", Target: "REJECT", Key: "AND,((NETWORK,UDP),(DST-PORT,443))"},
		"MATCH,节点选择":                                {Type: "MATCH", Target: "节点选择", Key: "MATCH"},
		"GEOIP,CN":                                  {Type: "GEOIP", Payload: "", Target: "", Key: "GEOIP,CN"},
		"SUB-RULE,(NETWORK,TCP),sub":                {Type: "SUB-RULE", Payload: "(NETWORK,TCP)", Target: "sub", Key: "SUB-RULE,(NETWORK,TCP)"},
	} {
		if got := parseRuleParts(text); got != want {
			t.Errorf("%s: %+v, want %+v", text, got, want)
		}
	}
	if got := withTarget("IP-CIDR,10.0.0.0/8,DIRECT,no-resolve", "AI"); got != "IP-CIDR,10.0.0.0/8,AI,no-resolve" {
		t.Errorf("withTarget kept options wrong: %s", got)
	}
}

func TestTopologyListsEveryRuleWithHits(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	activeTopologyProfile(t, service)
	dataplane.connections = []Connection{
		{Rule: "DomainSuffix", RulePayload: "openai.com", UpSpeed: 10, DownSpeed: 90},
		{Rule: "DomainSuffix", RulePayload: "openai.com"},
		{Rule: "IPCIDR", RulePayload: "10.0.0.0/8"},
		{Rule: "Match", RulePayload: ""},
		{Rule: "Direct", RulePayload: "unknown"},
	}
	topology, err := service.Topology(ctx, TopologyQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if topology.AllRules != 6 || topology.Total != 6 || len(topology.Rules) != 6 || !topology.HitsKnown || topology.Connections != 5 {
		t.Fatalf("topology = %+v", topology)
	}
	wantKinds := []string{TargetGroup, TargetReject, TargetDirect, TargetNode, TargetReject, TargetGroup}
	wantHits := []int{2, 0, 1, 0, 0, 1}
	for index, rule := range topology.Rules {
		if rule.Index != index || rule.TargetKind != wantKinds[index] || rule.Hits != wantHits[index] {
			t.Errorf("rule %d = %+v", index, rule)
		}
	}
	if topology.Rules[0].Rate != 100 || !topology.Rules[5].Fallback || topology.Rules[0].Source != SourceProfile {
		t.Errorf("rate / fallback / source: %+v %+v", topology.Rules[0], topology.Rules[5])
	}
	if topology.Kinds[TargetReject] != 2 || topology.Groups["AI"].Type != "select" || topology.Groups["AI"].Size != 2 || topology.Groups["节点选择"].Rules != 1 {
		t.Errorf("kinds / groups: %+v %+v", topology.Kinds, topology.Groups)
	}
	page, _ := service.Topology(ctx, TopologyQuery{Kind: TargetReject, Limit: 1, Offset: 1})
	if page.Total != 2 || len(page.Rules) != 1 || page.Rules[0].Type != "RULE-SET" || len(page.Groups) != 0 {
		t.Errorf("filtered page = %+v", page)
	}
	if hit, _ := service.Topology(ctx, TopologyQuery{HitOnly: true, Q: "OPENAI"}); hit.Total != 1 {
		t.Errorf("hit + q filter = %+v", hit)
	}
	if _, err := service.Topology(ctx, TopologyQuery{Limit: maxTopologyLimit + 1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("oversized limit: %v", err)
	}
}

func TestRetargetRuleThroughRulesLayer(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	view := activeTopologyProfile(t, service)
	applies := dataplane.applies
	result, err := service.RetargetRule(ctx, "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve", "AI", nil)
	if err != nil || result.Rule != "IP-CIDR,10.0.0.0/8,AI,no-resolve" || result.Scope != view.ID || dataplane.applies != applies+1 {
		t.Fatalf("retarget = %+v %v (applies %d -> %d)", result, err, applies, dataplane.applies)
	}
	document, _ := service.ClientDocument(ctx)
	if rules := asList(document.Config["rules"]); ruleText(rules[2]) != "IP-CIDR,10.0.0.0/8,AI,no-resolve" || len(rules) != 6 {
		t.Fatalf("compiled rules = %v", rules)
	}
	topology, _ := service.Topology(ctx, TopologyQuery{EditedOnly: true})
	if topology.Total != 1 || topology.Rules[0].Index != 2 || topology.Rules[0].TargetKind != TargetGroup {
		t.Fatalf("edited rules = %+v", topology.Rules)
	}
	// reset: an empty target drops the entry and the rule reads as the profile wrote it
	if _, err := service.RetargetRule(ctx, result.Rule, "", nil); err != nil {
		t.Fatal(err)
	}
	if layer, _ := service.Enhancement(ctx, view.ID, KindRules); strings.Contains(layer, "10.0.0.0/8") {
		t.Fatalf("reset left the entry: %q", layer)
	}
	document, _ = service.ClientDocument(ctx)
	if rules := asList(document.Config["rules"]); ruleText(rules[2]) != "IP-CIDR,10.0.0.0/8,DIRECT,no-resolve" {
		t.Fatalf("after reset = %v", rules)
	}
}

func TestRetargetRuleRefusals(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	view := activeTopologyProfile(t, service)
	revision := service.Revision()
	if _, err := service.RetargetRule(ctx, "DOMAIN,nope.example,AI", "DIRECT", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown rule: %v", err)
	}
	if _, err := service.RetargetRule(ctx, "MATCH,节点选择", "没有", nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown target: %v", err)
	}
	stale := revision - 1
	if _, err := service.RetargetRule(ctx, "MATCH,节点选择", "DIRECT", &stale); !errors.Is(err, ErrRevisionConflict) {
		t.Errorf("stale revision: %v", err)
	}
	dataplane.applyErr = errors.New("mihomo refused")
	if _, err := service.RetargetRule(ctx, "MATCH,节点选择", "DIRECT", nil); err == nil {
		t.Errorf("a refused apply was accepted")
	}
	dataplane.applyErr = nil
	if layer, _ := service.Enhancement(ctx, view.ID, KindRules); layer != "" {
		t.Errorf("a refused change stayed in the layer: %q", layer)
	}
	document, _ := service.ClientDocument(ctx)
	if rules := asList(document.Config["rules"]); ruleText(rules[5]) != "MATCH,节点选择" {
		t.Errorf("rules after refusals = %v", rules)
	}
}
