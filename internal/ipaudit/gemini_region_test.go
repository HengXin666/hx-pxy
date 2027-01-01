package ipaudit

import (
	"slices"
	"testing"
)

func geminiPage(region string) Response {
	return Response{Status: 200, Body: []byte(`[null,2,1,200,"` + region + `"]`)}
}

// The Gemini page opens in Hong Kong too; only the region it reports tells
// that Gemini and Code Assist refuse service there (#235).
func TestGeminiInAnUnsupportedRegionIsNotUsable(t *testing.T) {
	const ip = "203.0.113.10"
	net := exitNet(ip, cleanGuest(ip))
	net["https://gemini.google.com/"] = geminiPage("HKG")
	report := audit(t, net)
	if gemini := report.AI[ServiceGemini]; gemini.Access != AccessNo || gemini.Region != "HKG" {
		t.Fatalf("gemini = %+v, want no in HKG", gemini)
	}
	if report.HasTag(TagGemini) || report.HasTag(TagGeminiRegion) {
		t.Fatalf("tags = %v", report.Tags)
	}
}

func TestGeminiInASupportedRegionIsTaggedVerified(t *testing.T) {
	const ip = "203.0.113.10"
	net := exitNet(ip, cleanGuest(ip))
	net["https://gemini.google.com/"] = geminiPage("JPN")
	report := audit(t, net)
	if gemini := report.AI[ServiceGemini]; gemini.Access != AccessYes || gemini.Region != "JPN" {
		t.Fatalf("gemini = %+v, want yes in JPN", gemini)
	}
	if !report.HasTag(TagGemini) || !report.HasTag(TagGeminiRegion) {
		t.Fatalf("tags = %v", report.Tags)
	}
}

// A summary stored before the region check has gemini but not
// gemini-region, so it stays out of the Gemini class until audited again.
func TestGeminiClassNeedsTheRegionCheck(t *testing.T) {
	if slices.Contains(Classify(TypeDatacenter, GradeB, []Tag{TagGemini}), ClassGemini) {
		t.Fatal("an old gemini tag alone must not join the Gemini class")
	}
	if !slices.Contains(Classify(TypeDatacenter, GradeB, []Tag{TagGemini, TagGeminiRegion}), ClassGemini) {
		t.Fatal("a verified Gemini exit graded B belongs to the Gemini class")
	}
	if slices.Contains(Classify(TypeDatacenter, GradeD, []Tag{TagGemini, TagGeminiRegion}), ClassGemini) {
		t.Fatal("a polluted exit stays out of the Gemini class")
	}
}
