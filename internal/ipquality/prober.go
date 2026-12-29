package ipquality

import (
	"context"
	"errors"
	"strings"
	"time"
)

const (
	// DefaultTTL is how long a report stands before the exit is probed again
	DefaultTTL = 24 * time.Hour
	// requestTimeout bounds each request through the node
	requestTimeout = 10 * time.Second
	errorLimit     = 200
)

// Options picks the optional parts of a probe.
type Options struct {
	// Media adds the YouTube and Netflix region checks
	Media bool
	// Fresh ignores the cache
	Fresh bool
}

// Prober runs providers and unlock checks through one node at a time; the
// caller owns concurrency (one background worker, see docs/IP_QUALITY.md).
type Prober struct {
	Providers []Provider
	Checks    map[Service]UnlockCheck
	Cache     *Cache
	Limits    *Limiter
	Now       func() time.Time
}

// NewProber is the keyless default set with a cache of 4096 exits.
func NewProber() *Prober {
	return &Prober{
		Providers: DefaultProviders(),
		Checks:    DefaultUnlockChecks,
		Cache:     NewCache(DefaultTTL, 4096),
		Limits:    NewLimiter(time.Now),
		Now:       time.Now,
	}
}

func (o Options) services() []Service {
	services := append([]Service{}, AIServices...)
	if o.Media {
		services = append(services, ServiceYouTube, ServiceNetflix)
	}
	return services
}

// Probe classifies the exit of the node behind fetch. It never fails: what
// could not be learned is in Report.Errors and the report is not OK.
/*
出口 IP 质量经节点探测, 免密钥来源可插拔, 按出口 IP 缓存
.agents/notes/implemented/feature/2026-12-29-ip-quality.md
*/
func (p *Prober) Probe(ctx context.Context, fetch Fetcher, options Options) Report {
	report := Report{Risk: RiskUnknown, Tags: []Tag{}, Sources: []string{}, Errors: map[string]string{}}
	bounded := boundedFetcher{fetch}
	ip, traceCountry, err := Trace(ctx, bounded, traceV4URL)
	if err != nil {
		report.Errors[traceSource] = errorText(err)
	} else {
		report.Sources = append(report.Sources, traceSource)
	}
	if ip != "" && !options.Fresh {
		if cached, ok := p.Cache.Get(ip, p.Now()); ok && covers(cached, options) {
			cached.Cached = true
			return cached
		}
	}
	answers := []Facts{}
	for _, provider := range p.Providers {
		facts, err := p.lookup(ctx, provider, bounded)
		if err != nil {
			report.Errors[provider.Name()] = errorText(err)
			continue
		}
		answers = append(answers, facts)
		report.Sources = append(report.Sources, provider.Name())
	}
	facts := merge(answers)
	report.IP = firstNonEmpty(ip, facts.IP)
	report.ASN, report.Org, report.City = facts.ASN, facts.Org, facts.City
	report.Country = firstNonEmpty(facts.Country, traceCountry)
	report.Proxy, report.VPN, report.Tor, report.Abuser = facts.Proxy, facts.VPN, facts.Tor, facts.Abuser
	report.At = p.Now().UTC()
	if !report.OK() {
		Classify(&report, facts)
		return report
	}
	if v6, _, err := Trace(ctx, bounded, traceV6URL); err == nil && strings.Contains(v6, ":") {
		report.IPv6, report.HasIPv6 = v6, true
	}
	report.Unlock = map[Service]Unlock{}
	for _, service := range options.services() {
		if check, ok := p.Checks[service]; ok {
			report.Unlock[service] = check.Check(ctx, bounded)
		}
	}
	Classify(&report, facts)
	if len(report.Errors) == 0 {
		report.Errors = nil
	}
	p.Cache.Put(report, p.Now())
	return report
}

func (p *Prober) lookup(ctx context.Context, provider Provider, fetch Fetcher) (Facts, error) {
	if err := p.Limits.Wait(ctx, provider.Name(), provider.Interval()); err != nil {
		return Facts{}, err
	}
	facts, err := provider.Lookup(ctx, fetch)
	if errors.Is(err, ErrRateLimited) {
		p.Limits.Rest(provider.Name())
	}
	return facts, err
}

// covers reports whether a cached report answers every check asked for.
func covers(report Report, options Options) bool {
	for _, service := range options.services() {
		if _, ok := report.Unlock[service]; !ok {
			return false
		}
	}
	return true
}

// boundedFetcher gives every request its own deadline.
type boundedFetcher struct{ next Fetcher }

func (b boundedFetcher) Get(ctx context.Context, url string) (Response, error) {
	ctx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	return b.next.Get(ctx, url)
}

func errorText(err error) string {
	text := err.Error()
	if len(text) > errorLimit {
		return text[:errorLimit]
	}
	return text
}
