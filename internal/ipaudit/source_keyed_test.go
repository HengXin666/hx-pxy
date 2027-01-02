package ipaudit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeKey builds a stand-in owner key at run time, so no literal in the
// repo looks like a credential
func fakeKey(name string) string { return "fixture-" + name + "-" + strconv.Itoa(len(name)) }

func recorded(t *testing.T, name string, status int) Response {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "keyed", name))
	if err != nil {
		t.Fatal(err)
	}
	return Response{Status: status, Body: body}
}

func ipqsURL(ip string) string {
	return "https://www.ipqualityscore.com/api/json/ip?strictness=1&allow_public_access_points=true&ip=" + ip
}

func ipdataURL(ip, key string) string {
	return "https://api.ipdata.co/" + ip + "?fields=ip,country_code,asn,threat&api-key=" + key
}

// cleanDatacenter is the clean datacenter exit that grades A without keys
func cleanDatacenter(ip string) fixtureNet {
	net := exitNet(ip, cleanGuest(ip))
	net["https://api.ipapi.is/"] = ipapiIs(ip, "hosting", "hosting", true, false)
	net["https://proxycheck.io/v2/"+ip+"?vpn=1&asn=1&risk=1"] = proxycheck(ip, "Hosting")
	return net
}

// headerNet records the IPQS key header and every URL asked
type headerNet struct {
	fixtureNet
	ipqsKey string
	urls    []string
}

func (h *headerNet) Get(ctx context.Context, request Request) (Response, error) {
	h.urls = append(h.urls, request.URL)
	if strings.HasPrefix(request.URL, "https://www.ipqualityscore.com/") {
		h.ipqsKey = request.Header.Get("Ipqs-Key")
	}
	return h.fixtureNet.Get(ctx, request)
}

func fromSource(report Report, source string) []Finding {
	found := []Finding{}
	for _, finding := range report.Findings {
		if finding.Source == source {
			found = append(found, finding)
		}
	}
	return found
}

// Without keys the new sources add nothing and the grade stays where it was
func TestKeyedSourcesOffLeaveReportUnchanged(t *testing.T) {
	const ip = "203.0.113.10"
	report := audit(t, cleanDatacenter(ip))
	if report.Quality.Grade != GradeA {
		t.Fatalf("baseline quality = %+v", report.Quality)
	}
	for _, source := range []string{"ipqualityscore", "ipdata"} {
		if skipped(report, source) != SkipNoKey || len(fromSource(report, source)) != 0 {
			t.Fatalf("%s without a key: skipped %q, findings %v", source, skipped(report, source), fromSource(report, source))
		}
	}
}

// A dirty exit: IPQS VPN flag (-10), fraud score 88 (-15) and recent abuse
// (-10); ipdata known attacker (-30). The key never reaches a URL or report
func TestKeyedSourcesGradeDirtyExit(t *testing.T) {
	const ip = "203.0.113.10"
	keys := Keys{IPQualityScore: fakeKey("ipqs"), IPData: fakeKey("ipdata")}
	baseline := audit(t, cleanDatacenter(ip))
	net := &headerNet{fixtureNet: cleanDatacenter(ip)}
	net.fixtureNet[ipqsURL(ip)] = recorded(t, "ipqs-dirty.json", 200)
	net.fixtureNet[ipdataURL(ip, keys.IPData)] = recorded(t, "ipdata-attacker.json", 200)
	report := testAuditor().Audit(context.Background(), net, Options{Keys: keys})

	if net.ipqsKey != keys.IPQualityScore {
		t.Fatalf("IPQS key header = %q", net.ipqsKey)
	}
	for _, address := range net.urls {
		if strings.Contains(address, keys.IPQualityScore) {
			t.Fatalf("IPQS key in a URL: %s", address)
		}
	}
	encoded, _ := json.Marshal(report)
	if strings.Contains(string(encoded), "fixture-") {
		t.Fatalf("a key leaked into the report: %s", encoded)
	}
	if want := baseline.Quality.Score - 65; report.Quality.Score != want || report.Quality.Grade != GradeF {
		t.Fatalf("quality = %+v, want score %d", report.Quality, want)
	}
	if BandOf(report.Type.Type, report.Type.Origin, report.Quality.Grade) != BandPolluted {
		t.Fatalf("band = %s", BandOf(report.Type.Type, report.Type.Origin, report.Quality.Grade))
	}
	if report.Type.Type != TypeDatacenter {
		t.Fatalf("type = %+v", report.Type)
	}
	if risk, _ := findingWith(report, "ipqualityscore", CheckRisk); risk.Signal != SignalBad || risk.Penalty != 15 || risk.Value != "88" {
		t.Fatalf("ipqs fraud score = %+v", risk)
	}
	if abuse, _ := findingWith(report, "ipqualityscore", CheckReports); abuse.Penalty != 10 || abuse.Kind != KindReports {
		t.Fatalf("ipqs abuse = %+v", abuse)
	}
	if attacker, _ := findingWith(report, "ipdata", CheckRisk); attacker.Penalty != 30 || attacker.Kind != KindThreat {
		t.Fatalf("ipdata attacker = %+v", attacker)
	}
	if lists, ok := findingWith(report, "ipdata", CheckBlocklist); !ok || lists.Signal != SignalInfo || lists.Value != "2" {
		t.Fatalf("ipdata blocklists = %+v", lists)
	}
	for _, finding := range append(fromSource(report, "ipqualityscore"), fromSource(report, "ipdata")...) {
		if finding.URL == "" || strings.Contains(finding.URL, "fixture-") {
			t.Fatalf("finding url = %q", finding.URL)
		}
	}
}

// Clean answers add good findings and residential / ISP votes
func TestKeyedSourcesCleanResidential(t *testing.T) {
	const ip = "192.0.2.20"
	keys := Keys{IPQualityScore: fakeKey("ipqs"), IPData: fakeKey("ipdata")}
	net := exitNet(ip, cleanGuest(ip))
	net[ipqsURL(ip)] = recorded(t, "ipqs-clean.json", 200)
	net[ipdataURL(ip, keys.IPData)] = recorded(t, "ipdata-clean.json", 200)
	report := testAuditor().Audit(context.Background(), net, Options{Keys: keys})
	for _, finding := range append(fromSource(report, "ipqualityscore"), fromSource(report, "ipdata")...) {
		if finding.Signal == SignalBad {
			t.Fatalf("clean answer gave a bad finding: %+v", finding)
		}
	}
	if report.Type.Type != TypeResidential {
		t.Fatalf("type = %+v", report.Type)
	}
	if report.Quality.Grade != GradeA && report.Quality.Grade != GradeB {
		t.Fatalf("quality = %+v", report.Quality)
	}
}

// A spent provider quota skips the source and rests it until the next UTC
// day; the daily cap stops calls before the provider's free tier runs out
func TestKeyedSourcesRespectQuota(t *testing.T) {
	const ip = "203.0.113.10"
	keys := Keys{IPQualityScore: fakeKey("ipqs"), IPData: fakeKey("ipdata")}
	net := cleanDatacenter(ip)
	net[ipqsURL(ip)] = recorded(t, "ipqs-no-credits.json", 200)
	net[ipdataURL(ip, keys.IPData)] = recorded(t, "ipdata-quota.json", 403)
	auditor := testAuditor()
	report := auditor.Audit(context.Background(), net, Options{Keys: keys})
	for _, source := range []string{"ipqualityscore", "ipdata"} {
		if skipped(report, source) != SkipRateLimited {
			t.Fatalf("%s skipped = %q", source, skipped(report, source))
		}
		if until := auditor.Limits.resting[source]; !until.Equal(time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)) {
			t.Fatalf("%s rests until %v, want next UTC midnight", source, until)
		}
	}

	now := testClock
	limiter := NewLimiter(func() time.Time { return now })
	for range 2 {
		if err := limiter.Spend("ipqualityscore", 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := limiter.Spend("ipqualityscore", 2); err != ErrQuotaExhausted {
		t.Fatalf("third call over a cap of 2 = %v", err)
	}
	if err := limiter.Spend("other", 0); err != nil {
		t.Fatalf("no cap = %v", err)
	}
	now = now.Add(24 * time.Hour)
	if err := limiter.Spend("ipqualityscore", 2); err != nil {
		t.Fatalf("a new UTC day resets the cap: %v", err)
	}
}

// The cap counts only calls made with the owner's key, and the auditor
// skips a capped source without calling it
func TestAuditorSkipsCappedSource(t *testing.T) {
	const ip = "203.0.113.10"
	keys := Keys{IPQualityScore: fakeKey("ipqs")}
	auditor := testAuditor()
	for range ipqsDailyCap {
		_ = auditor.Limits.Spend("ipqualityscore", ipqsDailyCap)
	}
	net := &headerNet{fixtureNet: cleanDatacenter(ip)}
	net.fixtureNet[ipqsURL(ip)] = recorded(t, "ipqs-dirty.json", 200)
	report := auditor.Audit(context.Background(), net, Options{Keys: keys})
	if skipped(report, "ipqualityscore") != SkipRateLimited || net.ipqsKey != "" {
		t.Fatalf("capped IPQS: skipped %q, called with key %v", skipped(report, "ipqualityscore"), net.ipqsKey != "")
	}
}
