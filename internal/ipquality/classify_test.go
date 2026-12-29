package ipquality

import (
	"reflect"
	"testing"
	"time"
)

func TestClassifyType(t *testing.T) {
	cases := []struct {
		name  string
		facts Facts
		want  Type
	}{
		{"nobody typed it", Facts{Hosting: true}, TypeUnknown},
		{"mobile beats hosting", Facts{Typed: true, Mobile: true, Hosting: true}, TypeMobile},
		{"datacenter range", Facts{Typed: true, Datacenter: true, Hosting: true}, TypeDatacenter},
		{"hosting asn", Facts{Typed: true, Hosting: true}, TypeHosting},
		{"business line", Facts{Typed: true, Business: true}, TypeISP},
		{"flagged proxy on a home range", Facts{Typed: true, Proxy: true}, TypeISP},
		{"plain home range", Facts{Typed: true}, TypeResidential},
	}
	for _, c := range cases {
		if got := classifyType(c.facts); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestMergeKeepsFirstIdentityAndWorstRisk(t *testing.T) {
	merged := merge([]Facts{
		{IP: "203.0.113.1", Org: "First", Risk: 15},
		{IP: "203.0.113.2", Org: "Second", ASN: 7, Country: "JP", Proxy: true, Risk: RiskUnknown},
		{Risk: 45},
	})
	want := Facts{IP: "203.0.113.1", Org: "First", ASN: 7, Country: "JP", Proxy: true, Risk: 45}
	if merged != want {
		t.Fatalf("merged = %+v", merged)
	}
}

func TestRiskFloors(t *testing.T) {
	if got := riskScore(Facts{Risk: RiskUnknown}); got != RiskUnknown {
		t.Fatalf("no data: %d", got)
	}
	if got := riskScore(Facts{Risk: 5, Tor: true}); got != 95 {
		t.Fatalf("tor: %d", got)
	}
	if got := riskScore(Facts{Risk: 90, Hosting: true}); got != 90 {
		t.Fatalf("a floor never lowers the score: %d", got)
	}
}

func TestTagsNeedEveryAIService(t *testing.T) {
	report := Report{Type: TypeMobile, Risk: 50, Unlock: map[Service]Unlock{
		ServiceClaude: {Status: UnlockYes}, ServiceOpenAI: {Status: UnlockYes}, ServiceGemini: {Status: UnlockUnknown},
	}}
	if got := Tags(report); !reflect.DeepEqual(got, []Tag{TagClaude, TagMobile, TagOpenAI}) {
		t.Fatalf("tags = %v", got)
	}
	for tag := range allTags() {
		if Labels[tag] == "" {
			t.Errorf("tag %q has no label", tag)
		}
	}
}

func allTags() map[Tag]bool {
	set := map[Tag]bool{TagResidential: true, TagISP: true, TagMobile: true, TagDatacenter: true,
		TagHighRisk: true, TagClean: true, TagIPv6: true, TagAIOK: true}
	for _, tag := range serviceTags {
		set[tag] = true
	}
	return set
}

func TestParsers(t *testing.T) {
	if asn, org := splitAS("AS15169 Google LLC"); asn != 15169 || org != "Google LLC" {
		t.Fatalf("splitAS = %d %q", asn, org)
	}
	if asn, org := splitAS("Some ISP"); asn != 0 || org != "Some ISP" {
		t.Fatalf("splitAS without number = %d %q", asn, org)
	}
	for score, want := range map[string]int{"0.0013 (Low)": 15, "0.2 (Very High)": 90, "0.05": RiskUnknown, "": RiskUnknown} {
		if got := abuserRisk(score); got != want {
			t.Errorf("abuserRisk(%q) = %d, want %d", score, got, want)
		}
	}
}

func TestCacheDropsOldestPastLimit(t *testing.T) {
	base := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)
	cache := NewCache(time.Hour, 2)
	for i, ip := range []string{"a", "b", "c"} {
		cache.Put(Report{IP: ip, At: base.Add(time.Duration(i) * time.Minute)}, base.Add(3*time.Minute))
	}
	if _, ok := cache.Get("a", base.Add(3*time.Minute)); ok {
		t.Fatal("oldest entry survived past the limit")
	}
	if _, ok := cache.Get("c", base.Add(3*time.Minute)); !ok {
		t.Fatal("newest entry missing")
	}
	cache.Put(Report{}, base)
	if len(cache.entries) != 2 {
		t.Fatalf("a report without an IP was cached: %d", len(cache.entries))
	}
}
