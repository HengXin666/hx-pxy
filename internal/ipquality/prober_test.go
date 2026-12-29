package ipquality

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"
)

// fixtureFetcher answers from testdata/<exit>; an unknown URL fails like a
// dial that the node refused.
type fixtureFetcher struct {
	t     *testing.T
	dir   string
	index map[string]struct {
		Status   int    `json:"status"`
		Location string `json:"location"`
		File     string `json:"file"`
	}
	mu    sync.Mutex
	asked []string
}

func fixtures(t *testing.T, exit string) *fixtureFetcher {
	t.Helper()
	fetcher := &fixtureFetcher{t: t, dir: filepath.Join("testdata", exit)}
	raw, err := os.ReadFile(filepath.Join(fetcher.dir, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &fetcher.index); err != nil {
		t.Fatal(err)
	}
	return fetcher
}

func (f *fixtureFetcher) Get(_ context.Context, url string) (Response, error) {
	f.mu.Lock()
	f.asked = append(f.asked, url)
	f.mu.Unlock()
	entry, ok := f.index[url]
	if !ok {
		return Response{}, errors.New("connection refused")
	}
	response := Response{Status: entry.Status, Location: entry.Location}
	if entry.File != "" {
		body, err := os.ReadFile(filepath.Join(f.dir, entry.File))
		if err != nil {
			f.t.Fatal(err)
		}
		response.Body = body
	}
	return response, nil
}

func (f *fixtureFetcher) count(url string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, asked := range f.asked {
		if asked == url {
			n++
		}
	}
	return n
}

type fakeClock struct {
	mu    sync.Mutex
	at    time.Time
	slept time.Duration
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *fakeClock) sleep(_ context.Context, wait time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(wait)
	c.slept += wait
	return nil
}

func (c *fakeClock) advance(wait time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(wait)
}

func testProber() (*Prober, *fakeClock) {
	clock := &fakeClock{at: time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)}
	prober := NewProber()
	prober.Now = clock.now
	prober.Limits = NewLimiter(clock.now)
	prober.Limits.sleep = clock.sleep
	return prober, clock
}

func TestProbeResidentialExit(t *testing.T) {
	prober, _ := testProber()
	report := prober.Probe(context.Background(), fixtures(t, "home"), Options{})
	if report.IP != "203.0.113.7" || report.ASN != 7922 || report.Country != "US" || report.City != "San Jose" {
		t.Fatalf("identity = %+v", report)
	}
	if report.Org != "Comcast Cable Communications, LLC" {
		t.Fatalf("org = %q", report.Org)
	}
	if report.Type != TypeResidential || report.Risk != 15 {
		t.Fatalf("type %q risk %d", report.Type, report.Risk)
	}
	if !report.HasIPv6 || report.IPv6 != "2001:db8:85a3::7" {
		t.Fatalf("ipv6 = %v %q", report.HasIPv6, report.IPv6)
	}
	want := []Tag{TagAIOK, TagClaude, TagClean, TagGemini, TagIPv6, TagOpenAI, TagResidential}
	if !reflect.DeepEqual(report.Tags, want) {
		t.Fatalf("tags = %v, want %v", report.Tags, want)
	}
	if report.Unlock[ServiceGemini].Region != "USA" || report.Unlock[ServiceClaude].Region != "US" {
		t.Fatalf("regions = %+v", report.Unlock)
	}
	if report.Errors != nil {
		t.Fatalf("errors = %v", report.Errors)
	}
	if !reflect.DeepEqual(report.Sources, []string{"cloudflare", "ipapi.is", "ip-api", "ipinfo"}) {
		t.Fatalf("sources = %v", report.Sources)
	}
}

func TestProbeRecordedAWSExit(t *testing.T) {
	prober, _ := testProber()
	report := prober.Probe(context.Background(), fixtures(t, "aws"), Options{Media: true})
	if report.IP != "198.51.100.45" || report.ASN != 16509 || report.Org != "Amazon.com, Inc." {
		t.Fatalf("identity = %+v", report)
	}
	if report.Type != TypeHosting || report.Risk != 25 || report.HasIPv6 {
		t.Fatalf("type %q risk %d ipv6 %v", report.Type, report.Risk, report.HasIPv6)
	}
	claude := report.Unlock[ServiceClaude]
	if claude.Status != UnlockUnknown || claude.Error != "cloudflare challenge" {
		t.Fatalf("claude = %+v", claude)
	}
	if report.Unlock[ServiceOpenAI].Status != UnlockNo {
		t.Fatalf("openai = %+v", report.Unlock[ServiceOpenAI])
	}
	if got := report.Unlock[ServiceYouTube]; got.Status != UnlockYes || got.Region != "US" {
		t.Fatalf("youtube = %+v", got)
	}
	if report.Unlock[ServiceNetflix].Status != UnlockYes {
		t.Fatalf("netflix = %+v", report.Unlock[ServiceNetflix])
	}
	want := []Tag{TagDatacenter, TagGemini, TagNetflix, TagYouTube}
	if !reflect.DeepEqual(report.Tags, want) {
		t.Fatalf("tags = %v, want %v", report.Tags, want)
	}
	if report.Errors["ipapi.is"] != "answered 502" {
		t.Fatalf("errors = %v", report.Errors)
	}
}

func TestProbeAbusiveDatacenter(t *testing.T) {
	prober, _ := testProber()
	report := prober.Probe(context.Background(), fixtures(t, "hk-dc"), Options{})
	if report.Type != TypeDatacenter || report.Risk != 85 || !report.VPN || !report.Abuser {
		t.Fatalf("report = %+v", report)
	}
	for _, service := range AIServices {
		if report.Unlock[service].Status != UnlockNo {
			t.Fatalf("%s = %+v", service, report.Unlock[service])
		}
	}
	if !reflect.DeepEqual(report.Tags, []Tag{TagDatacenter, TagHighRisk}) {
		t.Fatalf("tags = %v", report.Tags)
	}
}

func TestProbeRateLimitedProvidersRest(t *testing.T) {
	prober, _ := testProber()
	fetch := fixtures(t, "limited")
	report := prober.Probe(context.Background(), fetch, Options{Fresh: true})
	if report.IP != "203.0.113.99" || report.ASN != 2516 || report.Country != "JP" {
		t.Fatalf("identity = %+v", report)
	}
	if report.Type != TypeUnknown || report.Risk != RiskUnknown {
		t.Fatalf("an exit no typing provider answered for must stay unknown: %q %d", report.Type, report.Risk)
	}
	if report.Errors["ip-api"] != ErrRateLimited.Error() || report.Errors["ipapi.is"] != ErrRateLimited.Error() {
		t.Fatalf("errors = %v", report.Errors)
	}
	prober.Probe(context.Background(), fetch, Options{Fresh: true})
	if fetch.count(ipapiIsURL) != 1 || fetch.count(ipAPIURL) != 1 {
		t.Fatalf("a rate-limited provider was asked again while resting: %v", fetch.asked)
	}
}

func TestProbeCachesByExitIP(t *testing.T) {
	prober, clock := testProber()
	fetch := fixtures(t, "home")
	first := prober.Probe(context.Background(), fetch, Options{})
	second := prober.Probe(context.Background(), fetch, Options{})
	if !second.Cached || second.IP != first.IP || !reflect.DeepEqual(second.Tags, first.Tags) {
		t.Fatalf("second = %+v", second)
	}
	if fetch.count(ipapiIsURL) != 1 || fetch.count(traceV4URL) != 2 {
		t.Fatalf("cache hit must cost only the trace: %v", fetch.asked)
	}
	if media := prober.Probe(context.Background(), fetch, Options{Media: true}); media.Cached {
		t.Fatal("a cached report without media checks cannot answer a media probe")
	}
	clock.advance(DefaultTTL)
	if expired := prober.Probe(context.Background(), fetch, Options{}); expired.Cached {
		t.Fatal("report past its TTL was served from cache")
	}
}

func TestProbeDeadNode(t *testing.T) {
	prober, _ := testProber()
	dead := FetcherFunc(func(context.Context, string) (Response, error) { return Response{}, errors.New("i/o timeout") })
	report := prober.Probe(context.Background(), dead, Options{})
	if report.OK() || report.Type != TypeUnknown || len(report.Tags) != 0 || report.Unlock != nil {
		t.Fatalf("report = %+v", report)
	}
	if len(report.Errors) != 4 {
		t.Fatalf("errors = %v", report.Errors)
	}
}

func TestLimiterSpacesCalls(t *testing.T) {
	prober, clock := testProber()
	for i := 0; i < 3; i++ {
		if err := prober.Limits.Wait(context.Background(), "p", time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if clock.slept != 2*time.Second {
		t.Fatalf("slept %v, want 2s", clock.slept)
	}
	prober.Limits.Rest("p")
	if err := prober.Limits.Wait(context.Background(), "p", time.Second); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("resting provider: %v", err)
	}
	clock.advance(rateLimitPenalty)
	if err := prober.Limits.Wait(context.Background(), "p", time.Second); err != nil {
		t.Fatalf("after rest: %v", err)
	}
}
