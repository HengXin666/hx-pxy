package ipaudit

import (
	"context"
	"testing"
)

func TestStreamingReadsNetflixAndYouTube(t *testing.T) {
	cases := []struct {
		name    string
		netflix Response
		youtube Response
		want    map[Stream]AIAccess
	}{
		{"licensed", Response{Status: 200}, Response{Status: 200, Body: []byte(`x"countryCode":"JP"x`)},
			map[Stream]AIAccess{StreamNetflix: {Access: AccessYes}, StreamYouTube: {Access: AccessYes, Region: "JP"}}},
		{"localized", Response{Status: 301, Location: "https://www.netflix.com/sg-zh/title/81280792"}, Response{Status: 200, Body: []byte("Premium is not available in your country")},
			map[Stream]AIAccess{StreamNetflix: {Access: AccessYes, Region: "SG"}, StreamYouTube: {Access: AccessNo}}},
		{"originals only", Response{Status: 404}, Response{Status: 500},
			map[Stream]AIAccess{StreamNetflix: {Access: AccessNo}, StreamYouTube: {Access: AccessUnknown}}},
	}
	for _, test := range cases {
		auditor := testAuditor()
		auditor.Sources = streamSources()
		report := auditor.Audit(context.Background(), exitNet("203.0.113.10", map[string]Response{
			netflixLicensedTitle: test.netflix, youtubePremium: test.youtube}), Options{})
		for stream, want := range test.want {
			if got := report.Streaming[stream]; got != want {
				t.Fatalf("%s %s = %+v, want %+v", test.name, stream, got, want)
			}
		}
		if (test.want[StreamNetflix].Access == AccessYes) != report.HasTag(TagNetflix) {
			t.Fatalf("%s netflix tag = %v", test.name, report.Tags)
		}
	}
}

func TestTraceThenAuditExitUsesTheCache(t *testing.T) {
	auditor := testAuditor()
	auditor.Sources = streamSources()
	net := exitNet("203.0.113.10", map[string]Response{netflixLicensedTitle: {Status: 200}})
	ip, err := auditor.Trace(context.Background(), net)
	if err != nil || ip != "203.0.113.10" {
		t.Fatalf("trace = %q, %v", ip, err)
	}
	first := auditor.AuditExit(context.Background(), net, ip, Options{})
	if first.Cached || !first.HasTag(TagNetflix) {
		t.Fatalf("first = %+v", first)
	}
	if again := auditor.AuditExit(context.Background(), net, ip, Options{}); !again.Cached {
		t.Fatal("a second audit of the exit inside TTL comes from the cache")
	}
	if fresh := auditor.AuditExit(context.Background(), net, ip, Options{Fresh: true}); fresh.Cached {
		t.Fatal("Fresh skips the cache")
	}
	if _, ok := auditor.Cache.Peek(ip); !ok {
		t.Fatal("Peek sees the stored report")
	}
}

func TestClassifyKeepsTypeAndQualityApart(t *testing.T) {
	ai := []Tag{TagClaude, TagGemini, TagOpenAI, TagNetflix}
	cases := []struct {
		ipType IPType
		grade  Grade
		tags   []Tag
		want   []Class
	}{
		{TypeResidential, GradeA, ai, []Class{ClassResidentialClean, ClassAI, ClassStreaming}},
		{TypeMobile, GradeB, nil, []Class{ClassResidentialClean}},
		{TypePseudo, GradeA, nil, []Class{ClassDatacenterClean}},
		{TypeDatacenter, GradeC, ai, []Class{ClassAI, ClassStreaming}},
		{TypeResidential, GradeF, ai, []Class{ClassPolluted}},
		{TypeUnknown, GradeUnknown, ai, []Class{}},
	}
	for _, test := range cases {
		got := Classify(test.ipType, test.grade, test.tags)
		if len(got) != len(test.want) {
			t.Fatalf("%s %s = %v, want %v", test.ipType, test.grade, got, test.want)
		}
		for i := range got {
			if got[i] != test.want[i] {
				t.Fatalf("%s %s = %v, want %v", test.ipType, test.grade, got, test.want)
			}
		}
	}
}
