package clientprofile

import (
	"context"
	"errors"
	"testing"
)

func sampleRules() []Rule {
	return []Rule{
		{Type: "ProcessName", Payload: "hx-pxyd", Proxy: "DIRECT", Source: SourceClient},
		{Type: "DomainSuffix", Payload: "bilibili.com", Proxy: "DIRECT", Source: SourceProfile},
		{Type: "DomainSuffix", Payload: "hdslb.com", Proxy: "DIRECT", Source: SourceProfile},
		{Type: "RuleSet", Payload: "cn", Proxy: "DIRECT", Source: SourceProfile},
		{Type: "DomainSuffix", Payload: "openai.com", Proxy: "美国", Source: "enhancement:rules"},
		{Type: "DomainSuffix", Payload: "biliapi.net", Proxy: "DIRECT", Source: SourceProfile},
		{Type: "Match", Payload: "", Proxy: "节点选择", Source: SourceProfile},
	}
}

func TestGroupRulesSegmentKeepsMatchOrder(t *testing.T) {
	providers := []RuleProvider{{Name: "cn", Behavior: "Domain", RuleCount: 5000}}
	got, err := GroupRules(sampleRules(), providers, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.By != RuleGroupSegment || got.Total != 7 || got.Matched != 7 {
		t.Fatalf("header = %+v", got)
	}
	wantSizes := []int{1, 3, 1, 1, 1}
	if len(got.Groups) != len(wantSizes) {
		t.Fatalf("groups = %d, want %d: %+v", len(got.Groups), len(wantSizes), got.Groups)
	}
	for index, size := range wantSizes {
		if got.Groups[index].Total != size {
			t.Fatalf("group %d total = %d, want %d", index, got.Groups[index].Total, size)
		}
	}
	bili := got.Groups[1]
	if bili.First != 2 || bili.Last != 4 || bili.Label != "订阅 → DIRECT" || bili.RuleSets != 1 || bili.Coverage != 5002 {
		t.Fatalf("bilibili segment = %+v", bili)
	}
	if set := bili.Rules[2]; set.SetCount != 5000 || set.SetBehavior != "Domain" || set.Index != 4 {
		t.Fatalf("rule-set row = %+v", set)
	}
}

func TestGroupRulesByProxyAndSearch(t *testing.T) {
	got, err := GroupRules(sampleRules(), nil, RuleGroupProxy, "BILI")
	if err != nil {
		t.Fatal(err)
	}
	if got.Matched != 2 || len(got.Groups) != 1 {
		t.Fatalf("search = %+v", got)
	}
	direct := got.Groups[0]
	if direct.Proxy != "DIRECT" || direct.Count != 2 || direct.Total != 5 {
		t.Fatalf("DIRECT group = %+v", direct)
	}
	if direct.Rules[0].Index != 2 || direct.Rules[1].Index != 6 {
		t.Fatalf("rows keep their table index: %+v", direct.Rules)
	}
	bySource, err := GroupRules(sampleRules(), nil, RuleGroupSource, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(bySource.Groups) != 3 || bySource.Groups[1].Label != "订阅" || bySource.Groups[2].Label != "增强 · rules" {
		t.Fatalf("by source = %+v", bySource.Groups)
	}
	if _, err := GroupRules(sampleRules(), nil, "weird", ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown by: %v", err)
	}
}

func TestRuleProvidersRefresh(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.providers = []RuleProvider{{Name: "z", RuleCount: 1}, {Name: "cn", Behavior: "Domain", RuleCount: 9}}
	list, err := service.RuleProviders(context.Background())
	if err != nil || len(list) != 2 || list[0].Name != "cn" {
		t.Fatalf("providers = %+v, %v", list, err)
	}
	provider, err := service.RefreshRuleProvider(context.Background(), "cn")
	if err != nil || provider.RuleCount != 9 || len(dataplane.refreshed) != 1 {
		t.Fatalf("refresh = %+v, %v", provider, err)
	}
	if _, err := service.RefreshRuleProvider(context.Background(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing provider: %v", err)
	}
}
