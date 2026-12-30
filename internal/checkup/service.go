package checkup

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/subscription"
)

// ErrBusy is a second checkup while one runs.
var ErrBusy = errors.New("checkup_busy")

// Time limits. Every layer reads at once, so a checkup takes as long as its
// slowest layer, never longer than Budget (the issue's "under 10 s").
const (
	Budget        = 9 * time.Second
	limitLocal    = 3 * time.Second // /status: systemctl and the desktop read-back
	limitList     = 2 * time.Second
	limitHost     = 1 * time.Second // /proc and ip route
	limitDNS      = 3 * time.Second
	limitDirect   = 5 * time.Second
	limitExit     = 7 * time.Second // the route explanation, then one URL test
	delayTimeout  = 5000            // ms the data plane waits for a URL test
	probeURL      = ProbeURL
	probeHost     = "www.google.com"
	directTestURL = "https://www.gstatic.com/generate_204"
)

// ProbeURL is the address whose exit the proxy check tests; DelayURL is
// the URL every delay test fetches.
const (
	ProbeURL = "https://www.google.com"
	DelayURL = directTestURL
)

// Client is the client layer as the checkup reads it.
type Client interface {
	Status(context.Context) (clientprofile.Status, error)
	ListProfiles(context.Context) (clientprofile.ProfileList, error)
	ExplainRoute(context.Context, clientprofile.ExplainRequest) (clientprofile.RouteExplanation, error)
	ProxyDelay(context.Context, string, clientprofile.DelayRequest) (int, error)
	ProxyDelays(context.Context, clientprofile.DelayBatchRequest, func(clientprofile.DelayBatchResult) error) error
	Groups(context.Context) ([]clientprofile.Group, error)
}

// Dataplane is the managed Mihomo.
type Dataplane interface {
	Status() mihomo.Status
	WithheldByReason() map[string]int
}

// Subscriptions lists the server subscriptions.
type Subscriptions interface {
	List(context.Context, int, int) ([]subscription.Subscription, error)
}

// Pins plans moving listeners off nodes that can no longer carry traffic.
type Pins interface {
	PinFacts(context.Context) ([]PinFact, error)
}

// ProxyBackends reads every system proxy backend with whether its port has
// a listener (envrepair.ProxyStates).
type ProxyBackends interface {
	ProxyBackends(context.Context) ([]ProxyBackendFact, error)
}

// Sources are what a checkup reads; a nil source is a layer this daemon
// does not have (Probe.Ran false). Host reads /proc, routes and DNS.
type Sources struct {
	Daemon        DaemonFacts
	Client        Client
	Dataplane     Dataplane
	Subscriptions Subscriptions
	Pins          Pins
	Proxies       ProxyBackends
	Host          Host
}

// Service runs checkups one at a time and holds the repair registry.
type Service struct {
	sources Sources
	repairs *Registry
	mu      sync.Mutex
	now     func() time.Time
	homeDir string
	budget  time.Duration
}

/*
一键诊断: 逐层查链路, 红灯给原因与修复建议
.agents/notes/implemented/feature/2026-12-29-checkup-chain.md
*/
func NewService(sources Sources) *Service {
	home, _ := os.UserHomeDir()
	if sources.Host == nil {
		sources.Host = SystemHost{ProcRoot: "/proc", ResolvConf: "/etc/resolv.conf", ConfigHome: configHome(home)}
	}
	return &Service{sources: sources, repairs: NewRegistry(), now: time.Now, homeDir: home, budget: Budget}
}

// Repairs is the registry Track 6 (environment repair) fills.
func (s *Service) Repairs() *Registry { return s.repairs }

// Run reads every layer at once under its own time limit and answers the
// redacted chain.
func (s *Service) Run(ctx context.Context) (Report, error) {
	if !s.mu.TryLock() {
		return Report{}, ErrBusy
	}
	defer s.mu.Unlock()
	return s.run(ctx), nil
}

func (s *Service) run(ctx context.Context) Report {
	started := s.now()
	ctx, cancel := context.WithTimeout(ctx, s.budget)
	defer cancel()
	facts := s.gather(ctx)
	report := Evaluate(facts)
	for index := range report.Checks {
		check := &report.Checks[index]
		check.Repairable = check.Action != "" && s.repairs.Has(check.Action)
		check.Detail = Redact(check.Detail, s.homeDir)
		check.Cause = Redact(check.Cause, s.homeDir)
	}
	report.Summary = Redact(report.Summary, s.homeDir)
	report.At = started.UTC()
	report.DurationMs = int(s.now().Sub(started).Milliseconds())
	return report
}

// gather reads the layers concurrently; each goroutine writes its own field
// and ends with its time limit (probe), so Wait is bounded by Budget.
func (s *Service) gather(ctx context.Context) Facts {
	facts := Facts{Daemon: s.sources.Daemon, Now: s.now()}
	if s.sources.Dataplane != nil {
		facts.Dataplane = dataplaneFacts(s.sources.Dataplane.Status(), s.sources.Dataplane.WithheldByReason())
	}
	var wait sync.WaitGroup
	run := func(work func()) {
		wait.Add(1)
		go func() { defer wait.Done(); work() }()
	}
	if client := s.sources.Client; client != nil {
		run(func() {
			facts.Client = probe(ctx, limitLocal, func(ctx context.Context) (ClientFacts, error) { return clientFacts(ctx, client) })
		})
		run(func() {
			facts.Direct = probe(ctx, limitDirect, func(ctx context.Context) (int, error) {
				return client.ProxyDelay(ctx, "DIRECT", clientprofile.DelayRequest{URL: directTestURL, TimeoutMs: delayTimeout})
			})
		})
		run(func() {
			facts.Exit = probe(ctx, limitExit, func(ctx context.Context) (ExitFact, error) { return exitFact(ctx, client) })
		})
		run(func() {
			facts.InfoNodes = probe(ctx, limitList, func(ctx context.Context) ([]string, error) { return infoNodes(ctx, client) })
		})
	}
	if subscriptions := s.sources.Subscriptions; subscriptions != nil {
		run(func() {
			facts.Subscriptions = probe(ctx, limitList, func(ctx context.Context) ([]SourceFact, error) { return serverSources(ctx, subscriptions) })
		})
	}
	if pins := s.sources.Pins; pins != nil {
		run(func() { facts.Pins = probe(ctx, limitList, pins.PinFacts) })
	}
	if proxies := s.sources.Proxies; proxies != nil {
		run(func() { facts.ProxyBackends = probe(ctx, limitLocal, proxies.ProxyBackends) })
	}
	host := s.sources.Host
	run(func() {
		facts.Processes = probe(ctx, limitHost, func(context.Context) ([]Process, error) { return host.Processes() })
	})
	run(func() { facts.RouteDevice = probe(ctx, limitHost, host.RouteDevice) })
	run(func() {
		facts.Nameservers = probe(ctx, limitHost, func(context.Context) ([]string, error) { return host.Nameservers() })
	})
	run(func() {
		facts.RemoteUnits = probe(ctx, limitHost, func(context.Context) ([]string, error) { return host.RemoteUnits() })
	})
	run(func() { facts.ClockSkew = probe(ctx, limitDNS, host.ClockSkew) })
	run(func() {
		facts.DNS = probe(ctx, limitDNS, func(ctx context.Context) (DNSFact, error) { return resolveFact(ctx, host, probeHost, s.now) })
		facts.DNS.Value.Host = probeHost
	})
	wait.Wait()
	return facts
}

// probe runs one read under its limit. A read that ignores its context is
// left to finish on its own; its answer is dropped.
func probe[T any](parent context.Context, limit time.Duration, read func(context.Context) (T, error)) Probe[T] {
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	type answer struct {
		value T
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		value, err := read(ctx)
		done <- answer{value, err}
	}()
	select {
	case got := <-done:
		result := Probe[T]{Value: got.value, Ran: true}
		if got.err != nil {
			result.Err = errorText(got.err)
		}
		return result
	case <-ctx.Done():
		return Probe[T]{Ran: true, Err: ErrTimeout}
	}
}

func errorText(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrTimeout
	}
	return err.Error()
}
