package ipaudit

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func findingWith(report Report, source string, check Check) (Finding, bool) {
	for _, finding := range report.Findings {
		if finding.Source == source && finding.Check == check {
			return finding, true
		}
	}
	return Finding{}, false
}

func skipped(report Report, source string) SkipReason {
	for _, skip := range report.Skipped {
		if skip.Source == source {
			return skip.Reason
		}
	}
	return ""
}

func TestRecordedAWSExitIsDatacenterWithGuestBlocks(t *testing.T) {
	auditor := testAuditor()
	report := auditor.Audit(context.Background(), loadFixture(t, "aws-oregon"), Options{})
	if report.IP != "198.51.100.45" || report.ASN != 16509 || report.Country != "US" {
		t.Fatalf("identity = %s AS%d %s", report.IP, report.ASN, report.Country)
	}
	if report.Type.Type != TypeDatacenter || report.Type.Origin != OriginUnknown {
		t.Fatalf("type = %+v; ARIN gives no registry country, so origin must stay unknown", report.Type)
	}
	if report.Quality.Grade != GradeC || report.Quality.Score != 75 {
		t.Fatalf("quality = %+v", report.Quality)
	}
	for _, reason := range report.Quality.Reasons {
		for _, index := range reason.Findings {
			finding := report.Findings[index]
			if finding.URL == "" || finding.At.IsZero() || finding.Source == "" {
				t.Fatalf("reason %q cites a finding without source, url or time: %+v", reason.Text, finding)
			}
		}
	}
	if reddit, _ := findingWith(report, "reddit", CheckGuest); reddit.Signal != SignalBad {
		t.Fatalf("reddit = %+v", reddit)
	}
	spamhaus := false
	for _, finding := range report.Findings {
		if finding.Source == "dnsbl" && strings.Contains(finding.Note, "Spamhaus") {
			spamhaus = finding.Signal == SignalInfo
		}
	}
	if !spamhaus {
		t.Fatal("a Spamhaus refusal must be recorded as unknown, not clean")
	}
	if skipped(report, "ipapi.is") != SkipFailed || skipped(report, "abuseipdb") != SkipNoKey || skipped(report, "cloudflare-radar") != SkipNoKey {
		t.Fatalf("skipped = %+v", report.Skipped)
	}
	if report.AI[ServiceOpenAI].Access != AccessNo || report.AI[ServiceClaude].Access != AccessYes {
		t.Fatalf("ai = %+v", report.AI)
	}
	if !report.HasTag(TagDatacenter) || !report.HasTag(GradeTag(GradeC)) || report.HasTag(TagAIClean) {
		t.Fatalf("tags = %v", report.Tags)
	}
	again := auditor.Audit(context.Background(), loadFixture(t, "aws-oregon"), Options{})
	if !again.Cached || again.Quality.Grade != report.Quality.Grade {
		t.Fatal("a second audit of the same exit inside TTL must come from the cache")
	}
}

func ipapiIs(ip, asnType, companyType string, datacenter, abuser bool) Response {
	body, _ := json.Marshal(map[string]any{
		"ip": ip, "is_datacenter": datacenter, "is_abuser": abuser,
		"asn":      map[string]any{"asn": 64500, "org": "Example Net", "type": asnType},
		"company":  map[string]any{"type": companyType},
		"location": map[string]any{"country_code": "US"},
	})
	return Response{Status: 200, Body: body}
}

func proxycheck(ip, kind string) Response {
	body, _ := json.Marshal(map[string]any{"status": "ok", ip: map[string]any{"isocode": "US", "proxy": "no", "type": kind, "risk": 0}})
	return Response{Status: 200, Body: body}
}

func audit(t *testing.T, net fixtureNet) Report {
	t.Helper()
	return testAuditor().Audit(context.Background(), net, Options{})
}

// The owner's rule: type and quality are separate. A clean datacenter and a
// clean pseudo-residential exit earn the same grade.
func TestCleanDatacenterAndCleanPseudoResidentialGradeAlike(t *testing.T) {
	const ip = "203.0.113.10"
	datacenter := exitNet(ip, cleanGuest(ip))
	datacenter["https://api.ipapi.is/"] = ipapiIs(ip, "hosting", "hosting", true, false)
	datacenter["https://proxycheck.io/v2/"+ip+"?vpn=1&asn=1&risk=1"] = proxycheck(ip, "Hosting")
	pseudo := exitNet(ip, cleanGuest(ip))
	pseudo["https://api.ipapi.is/"] = ipapiIs(ip, "isp", "hosting", true, false)
	pseudo["https://proxycheck.io/v2/"+ip+"?vpn=1&asn=1&risk=1"] = proxycheck(ip, "Hosting")

	dc, ps := audit(t, datacenter), audit(t, pseudo)
	if dc.Type.Type != TypeDatacenter || ps.Type.Type != TypePseudo {
		t.Fatalf("types = %s, %s", dc.Type.Type, ps.Type.Type)
	}
	if dc.Quality.Grade != GradeA || ps.Quality.Grade != GradeA || dc.Quality.Score != ps.Quality.Score {
		t.Fatalf("quality = %+v vs %+v", dc.Quality, ps.Quality)
	}
	if !ps.HasTag(TagPseudo) || !dc.HasTag(TagDatacenter) {
		t.Fatalf("tags = %v / %v", ps.Tags, dc.Tags)
	}
}

func TestBurntResidentialRanksLow(t *testing.T) {
	const ip = "192.0.2.20"
	net := exitNet(ip, cleanGuest(ip))
	net["https://api.ipapi.is/"] = ipapiIs(ip, "isp", "isp", false, true)
	net["https://proxycheck.io/v2/"+ip+"?vpn=1&asn=1&risk=1"] = proxycheck(ip, "Residential")
	net["https://www.google.com/search?q=weather&hl=en"] = Response{Status: 302, Location: "https://www.google.com/sorry/index?continue=x"}
	net["https://www.reddit.com/r/popular/"] = Response{Status: 403, Body: []byte("You've been blocked by network security.")}
	net["https://cloudflare-dns.com/dns-query?type=A&name=20.2.0.192.bl.spamcop.net"] = jsonAnswer(`{"Status":0,"Answer":[{"type":1,"data":"127.0.0.2"}]}`)
	net["https://api.greynoise.io/v3/community/"+ip] = jsonAnswer(`{"noise":true,"classification":"malicious"}`)

	report := audit(t, net)
	if report.Type.Type != TypeResidential || report.Type.Confidence == ConfidenceHigh {
		t.Fatalf("type = %+v; residential never reaches high confidence", report.Type)
	}
	if report.Quality.Grade != GradeF {
		t.Fatalf("quality = %+v", report.Quality)
	}
}

func TestNothingAnsweringStaysUnknown(t *testing.T) {
	report := audit(t, exitNet("203.0.113.10", nil))
	if report.Type.Type != TypeUnknown || report.Quality.Grade != GradeUnknown || report.Quality.Score != -1 {
		t.Fatalf("verdicts = %+v / %+v", report.Type, report.Quality)
	}
	if len(report.Tags) != 0 {
		t.Fatalf("unknown verdicts must add no tag: %v", report.Tags)
	}
	if skipped(report, "google") != SkipFailed {
		t.Fatalf("skipped = %+v", report.Skipped)
	}
}

func TestNoExitIPIsNotAudited(t *testing.T) {
	report := audit(t, fixtureNet{})
	if report.OK() || report.Quality.Grade != GradeUnknown || skipped(report, traceSource) != SkipFailed {
		t.Fatalf("report = %+v", report)
	}
}

func TestRegistryElsewhereIsBroadcast(t *testing.T) {
	const ip = "203.0.113.10"
	net := exitNet(ip, nil)
	net["https://api.ipapi.is/"] = ipapiIs(ip, "isp", "isp", false, false)
	net["https://rdap.org/ip/"+ip] = Response{Status: 302, Location: "https://rdap.db.ripe.net/ip/" + ip}
	net["https://rdap.db.ripe.net/ip/"+ip] = jsonAnswer(`{"handle":"203.0.113.0 - 203.0.113.255","name":"EXAMPLE-NET","country":"GB"}`)
	report := audit(t, net)
	if report.Type.Origin != OriginBroadcast || !report.HasTag(TagBroadcast) {
		t.Fatalf("origin = %+v", report.Type)
	}
}

func TestRegionBlockedAIIsNotAIClean(t *testing.T) {
	const ip = "203.0.113.10"
	net := exitNet(ip, cleanGuest(ip))
	net["https://claude.ai/"] = Response{Status: 307, Location: "https://claude.ai/app-unavailable-in-region"}
	net["https://api.anthropic.com/v1/messages"] = Response{Status: 403, Body: []byte(`{"error":{"type":"forbidden","message":"Request not allowed"}}`)}
	net["https://api.openai.com/v1/models"] = Response{Status: 403, Body: []byte(`{"error":{"code":"unsupported_country_region_territory"}}`)}
	net["https://gemini.google.com/"] = Response{Status: 200, Body: []byte("Gemini is not available in your country")}
	report := audit(t, net)
	for _, service := range AIServices {
		if report.AI[service].Access != AccessNo {
			t.Fatalf("%s = %+v", service, report.AI[service])
		}
	}
	if report.HasTag(TagAIClean) {
		t.Fatal("ai-clean needs every AI service reachable")
	}
	if report.Quality.Grade == GradeUnknown || report.Quality.Score < bandB {
		t.Fatalf("AI region policy must not move the quality grade: %+v", report.Quality)
	}
}

func TestKeysNeverReachFindings(t *testing.T) {
	const ip = "203.0.113.10"
	var sawHeader string
	net := exitNet(ip, nil)
	fetch := FetcherFunc(func(ctx context.Context, request Request) (Response, error) {
		switch {
		case request.URL == "https://ipinfo.io/json?token=SECRET-1":
			return jsonAnswer(`{"ip":"` + ip + `","country":"US","org":"AS64500 Example","privacy":{"vpn":true}}`), nil
		case strings.HasPrefix(request.URL, "https://api.abuseipdb.com/"):
			sawHeader = request.Header.Get("Key")
			return jsonAnswer(`{"data":{"abuseConfidenceScore":0,"totalReports":0}}`), nil
		}
		return net.Get(ctx, request)
	})
	report := testAuditor().Audit(context.Background(), fetch, Options{Keys: Keys{IPInfo: "SECRET-1", AbuseIPDB: "SECRET-2"}})
	encoded, _ := json.Marshal(report)
	if strings.Contains(string(encoded), "SECRET") {
		t.Fatalf("a key leaked into the report: %s", encoded)
	}
	if sawHeader != "SECRET-2" {
		t.Fatalf("abuseipdb key header = %q", sawHeader)
	}
	if vpn, ok := findingWith(report, "ipinfo", CheckPrivacy); !ok || vpn.Signal != SignalBad || vpn.URL != "https://ipinfo.io/"+ip {
		t.Fatalf("ipinfo privacy = %+v", vpn)
	}
	if reports, _ := findingWith(report, "abuseipdb", CheckReports); reports.Signal != SignalGood || reports.Kind != KindReports {
		t.Fatalf("abuseipdb = %+v", reports)
	}
}

func TestHTTPFetcherSendsHeadersAndKeepsRedirects(t *testing.T) {
	transport := roundTrip(func(request *http.Request) (*http.Response, error) {
		if request.Header.Get("Key") != "k" || request.Header.Get("User-Agent") == "" {
			t.Errorf("headers = %v", request.Header)
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"/next"}}, Body: http.NoBody}, nil
	})
	answer, err := NewHTTPFetcher(transport).Get(context.Background(), Request{URL: "https://example.test/", Header: http.Header{"Key": {"k"}}})
	if err != nil || answer.Status != 302 || answer.Location != "/next" {
		t.Fatalf("answer = %+v, %v", answer, err)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }
