package ipaudit

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultTTL is how long a report stands before the exit is audited again
	DefaultTTL = 24 * time.Hour
	// DefaultParallel is how many sources run at once through one node
	DefaultParallel = 4
	requestTimeout  = 10 * time.Second
	sourceTimeout   = 25 * time.Second
	errorLimit      = 200
	traceURL        = "https://1.1.1.1/cdn-cgi/trace"
	traceSource     = "cloudflare-trace"
)

// DefaultSources is every source in report order: type, reputation, guest
// tests, AI, then the ASN context that needs an ASN
func DefaultSources() []Source {
	sources := []Source{ipinfoSource(), ip2locationSource(), ipapiIsSource(), ipAPISource(), ippureSource(), rdapSource(),
		proxycheckSource(), layer3Source(), greynoiseSource(), dnsblSource(), abuseIPDBSource(), scamalyticsSource(),
		ipqsSource(), ipdataSource(), shodanSource()}
	sources = append(sources, guestSources()...)
	sources = append(sources, aiSources()...)
	sources = append(sources, streamSources()...)
	return append(sources, radarSource())
}

// Auditor runs the sources through one node at a time; the caller owns how
// many nodes run at once
type Auditor struct {
	Sources  []Source
	Cache    *Cache
	Limits   *Limiter
	Now      func() time.Time
	Parallel int
	// TraceURL answers the exit IP; tests point it at a local server
	TraceURL string
}

// NewAuditor is the default source set with a cache of 4096 exits
func NewAuditor() *Auditor {
	return &Auditor{Sources: DefaultSources(), Cache: NewCache(DefaultTTL, 4096), Limits: NewLimiter(time.Now),
		Now: time.Now, Parallel: DefaultParallel, TraceURL: traceURL}
}

// Options picks how one audit runs
type Options struct {
	// Fresh ignores the cache
	Fresh bool
	Keys  Keys
}

// Audit writes the report of the exit behind fetch. It never fails: what
// could not be learned is in Skipped and stays unknown
/*
出口 IP 验货单: 类型与质量分开裁决, 每条发现带来源与时间, 经节点探测
.agents/notes/implemented/feature/2026-12-29-ip-quality.md
*/
func (a *Auditor) Audit(ctx context.Context, fetch Fetcher, options Options) Report {
	ip, err := a.Trace(ctx, fetch)
	if err != nil {
		return a.untraced(err)
	}
	return a.AuditExit(ctx, fetch, ip, options)
}

// Trace reads the exit IP behind fetch: one request, the cheap half of an
// audit that tells which exit a node shares with others
func (a *Auditor) Trace(ctx context.Context, fetch Fetcher) (string, error) {
	ip, _, err := trace(ctx, boundedFetcher{fetch}, firstNonEmpty(a.TraceURL, traceURL))
	return ip, err
}

// AuditExit writes the report of ip, the exit Trace saw behind fetch; a
// fresh cached report of ip answers unless options.Fresh
func (a *Auditor) AuditExit(ctx context.Context, fetch Fetcher, ip string, options Options) Report {
	if !options.Fresh {
		if cached, ok := a.Cache.Get(ip, a.Now()); ok {
			cached.Cached = true
			return cached
		}
	}
	bounded := boundedFetcher{fetch}
	report := Report{Findings: []Finding{}, Tags: []Tag{}, AI: map[Service]AIAccess{}}
	env := Env{Fetch: bounded, IP: ip, Keys: options.Keys, Now: a.Now}
	results := a.runPhase(ctx, env, 1)
	for _, result := range results {
		for _, finding := range result.findings {
			if finding.Check == CheckASN && env.ASN == 0 {
				env.ASN, _ = strconv.Atoi(finding.Value)
			}
		}
	}
	results = append(results, a.runPhase(ctx, env, 2)...)
	a.assemble(&report, ip, results)
	a.Cache.Put(report, a.Now())
	return report
}

func (a *Auditor) untraced(err error) Report {
	report := Report{Findings: []Finding{}, Tags: []Tag{}}
	report.Skipped = []SourceError{{Source: traceSource, Reason: SkipFailed, Detail: errorText(err), At: a.Now().UTC()}}
	report.Type = TypeVerdict{Type: TypeUnknown, Origin: OriginUnknown, Reasons: []Reason{{Text: "没有拿到出口 IP"}}}
	report.Quality = QualityVerdict{Grade: GradeUnknown, Score: -1, Reasons: []Reason{{Text: "没有拿到出口 IP"}}}
	report.AI, report.Streaming = judgeAI(nil), judgeStreaming(nil)
	report.CheckedAt = a.Now().UTC()
	return report
}

type sourceResult struct {
	order    int
	findings []Finding
	seen     string
	skipped  *SourceError
}

func (a *Auditor) runPhase(ctx context.Context, env Env, phase int) []sourceResult {
	slots := make(chan struct{}, max(a.Parallel, 1))
	results := []sourceResult{}
	var mu sync.Mutex
	var wait sync.WaitGroup
	for order, source := range a.Sources {
		if source.Phase != phase {
			continue
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return
			}
			defer func() { <-slots }()
			result := a.runSource(ctx, env, source)
			result.order = order
			mu.Lock()
			results = append(results, result)
			mu.Unlock()
		}()
	}
	wait.Wait()
	return results
}

func (a *Auditor) runSource(ctx context.Context, env Env, source Source) sourceResult {
	notes := newNotes(env, source.Name)
	skip := func(reason SkipReason, err error) sourceResult {
		return sourceResult{skipped: &SourceError{Source: source.Name, Reason: reason, Detail: errorText(err), At: a.Now().UTC()}}
	}
	limit := limiterKey(source.Name, env)
	if err := a.Limits.Wait(ctx, limit, source.Interval); err != nil {
		return skip(SkipRateLimited, err)
	}
	if limit == source.Name {
		if err := a.Limits.Spend(limit, source.DailyCap); err != nil {
			return skip(SkipRateLimited, err)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	err := source.Collect(ctx, env, notes)
	switch {
	case errors.Is(err, ErrNoKey):
		return skip(SkipNoKey, err)
	case errors.Is(err, ErrQuotaExhausted):
		a.Limits.RestDay(limit)
		return skip(SkipRateLimited, err)
	case errors.Is(err, ErrRateLimited):
		a.Limits.Rest(limit)
		return skip(SkipRateLimited, err)
	case err != nil && len(notes.findings) == 0:
		return skip(SkipFailed, err)
	}
	return sourceResult{findings: notes.findings, seen: notes.seen}
}

// limiterKey spaces a source per exit: keyless quotas count per caller IP,
// which is the exit, so exits do not wait on each other; a source called
// with the owner's key shares that key's quota across every exit
func limiterKey(source string, env Env) string {
	keyed := map[string]string{"ipinfo": env.Keys.IPInfo, "ip2location": env.Keys.IP2Location, "proxycheck": env.Keys.ProxyCheck,
		"abuseipdb": env.Keys.AbuseIPDB, "scamalytics": env.Keys.Scamalytics, "cloudflare-radar": env.Keys.Cloudflare,
		"ipqualityscore": env.Keys.IPQualityScore, "ipdata": env.Keys.IPData}
	if keyed[source] != "" {
		return source
	}
	return source + "@" + env.IP
}

func (a *Auditor) assemble(report *Report, ip string, results []sourceResult) {
	sort.Slice(results, func(i, j int) bool { return results[i].order < results[j].order })
	others := map[string]bool{}
	for _, result := range results {
		report.Findings = append(report.Findings, result.findings...)
		if result.skipped != nil {
			report.Skipped = append(report.Skipped, *result.skipped)
		}
		if result.seen != "" && result.seen != ip && !others[result.seen] {
			others[result.seen] = true
			report.OtherExits = append(report.OtherExits, result.seen)
		}
	}
	report.IP = ip
	report.Country = country(report.Findings)
	for _, finding := range report.Findings {
		if finding.Check == CheckASN && report.ASN == 0 {
			report.ASN, _ = strconv.Atoi(finding.Value)
			report.Org = strings.TrimSpace(strings.TrimPrefix(finding.Note, "AS"+finding.Value))
		}
	}
	report.Type = judgeType(report.Findings)
	if len(report.OtherExits) > 0 {
		report.Type.Reasons = append(report.Type.Reasons, Reason{Text: "出口不固定: 来源看到了 " +
			strings.Join(report.OtherExits, ", ") + ", 各来源可能查的不是同一个地址"})
	}
	report.Quality = judgeQuality(report.Findings)
	report.AI = judgeAI(report.Findings)
	report.Streaming = judgeStreaming(report.Findings)
	report.CheckedAt = a.Now().UTC()
	report.Tags = Tags(*report)
}

// trace reads Cloudflare's trace page: the exit IP and its country
func trace(ctx context.Context, fetch Fetcher, address string) (ip, country string, err error) {
	answer, err := fetch.Get(ctx, Request{URL: address})
	if err != nil {
		return "", "", err
	}
	if answer.Status != 200 {
		return "", "", fmt.Errorf("trace answered %d", answer.Status)
	}
	values := map[string]string{}
	scanner := bufio.NewScanner(bytes.NewReader(answer.Body))
	for scanner.Scan() {
		if key, value, ok := strings.Cut(scanner.Text(), "="); ok {
			values[strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	if values["ip"] == "" {
		return "", "", fmt.Errorf("trace has no ip")
	}
	return values["ip"], strings.ToUpper(values["loc"]), nil
}

// boundedFetcher gives every request its own deadline
type boundedFetcher struct{ next Fetcher }

func (b boundedFetcher) Get(ctx context.Context, request Request) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return b.next.Get(ctx, request)
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	if len(text) > errorLimit {
		return text[:errorLimit]
	}
	return text
}
