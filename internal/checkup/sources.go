package checkup

import (
	"context"
	"net/netip"
	"time"
	"unicode/utf8"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
)

// maxSources bounds the subscription list one checkup reads.
const maxSources = 500

// fakeIPPool is Mihomo's default fake-ip range.
var fakeIPPool = netip.MustParsePrefix("198.18.0.0/15")

func dataplaneFacts(status mihomo.Status, withheld map[string]int) DataplaneFacts {
	facts := DataplaneFacts{
		Available: status.Available, Running: status.Running, State: status.State, PID: status.PID,
		Version: status.Version, LastError: status.LastError, Degraded: status.Degraded,
		ClientLayerError: status.ClientLayerError, DrainingPIDs: append([]int(nil), status.DrainingPIDs...),
		Withheld: withheld,
	}
	for _, conflict := range status.Conflicts {
		facts.Conflicts = append(facts.Conflicts, PortConflict{Endpoint: conflict.Endpoint, Port: conflict.Port,
			Comm: conflict.Comm, MovedTo: conflict.MovedTo})
	}
	return facts
}

func clientFacts(ctx context.Context, client Client) (ClientFacts, error) {
	status, err := client.Status(ctx)
	if err != nil {
		return ClientFacts{}, err
	}
	facts := ClientFacts{
		Mode: string(status.Mode), ActiveProfile: status.ActiveProfile,
		LastApplyError: status.Dataplane.LastApplyError, Coexist: status.Dataplane.Coexist,
		SystemProxy: SystemProxyFact{Enabled: status.SystemProxy.Enabled, Applied: status.SystemProxy.Applied, Desktop: status.SystemProxy.Desktop},
		TUN: TUNFact{Enabled: status.TUN.Enabled, Available: status.TUN.Available, Reason: status.TUN.Reason,
			Active: status.TUN.Active, ActiveReason: status.TUN.ActiveReason},
		ForeignTUN: append([]string(nil), status.ForeignTUN...),
		MixedPort:  status.Ports.Mixed,
	}
	foreign := status.ForeignProxy
	if foreign.Service != nil {
		facts.Verge.ServiceActive, facts.Verge.ServiceEnabled = foreign.Service.Active, foreign.Service.Enabled
	}
	for _, process := range foreign.Processes {
		facts.Verge.Processes = append(facts.Verge.Processes, process.Comm)
	}
	facts.Verge.TUN = append(facts.Verge.TUN, foreign.TUN...)
	profiles, err := client.ListProfiles(ctx)
	if err != nil {
		return facts, nil // the status alone still answers most layers
	}
	for _, profile := range profiles.Items {
		source := SourceFact{Kind: "profile", Name: profile.Name, Enabled: true, Active: profile.ID == profiles.Active}
		source.Usage = usageOf(profile.Usage)
		if profile.LastError != "" {
			source.FailureCode, source.FailureMessage, source.ConsecutiveFailures = shorten(profile.LastError, 60), profile.LastError, 1
		}
		facts.Profiles = append(facts.Profiles, source)
	}
	return facts, nil
}

func serverSources(ctx context.Context, subscriptions Subscriptions) ([]SourceFact, error) {
	items, err := subscriptions.List(ctx, maxSources, 0)
	if err != nil {
		return nil, err
	}
	sources := make([]SourceFact, 0, len(items))
	for _, item := range items {
		source := SourceFact{Kind: "server", Name: item.Name, Enabled: item.Enabled, ConsecutiveFailures: item.ConsecutiveFailures}
		if item.LastFailure != nil && item.ConsecutiveFailures > 0 {
			source.FailureCode, source.FailureMessage = item.LastFailure.Code, item.LastFailure.Message
		}
		sources = append(sources, source)
	}
	return sources, nil
}

// exitFact explains the probe URL without probing, then URL-tests the exit
// the rules pick.
func exitFact(ctx context.Context, client Client) (ExitFact, error) {
	explained, err := client.ExplainRoute(ctx, clientprofile.ExplainRequest{Host: probeURL, NoProbe: true})
	if err != nil {
		return ExitFact{}, err
	}
	fact := ExitFact{Host: explained.Host, Exit: explained.Exit}
	if explained.Rule != nil {
		fact.Rule = explained.Rule.Type
		if explained.Rule.Payload != "" {
			fact.Rule += "," + explained.Rule.Payload
		}
	}
	for _, hop := range explained.Chain {
		fact.Chain = append(fact.Chain, hop.Name)
	}
	switch fact.Exit {
	case "", "DIRECT", "REJECT", "REJECT-DROP":
		return fact, nil
	}
	fact.Group = ExitGroup(explained.Chain, fact.Exit)
	fact.Ms, err = client.ProxyDelay(ctx, fact.Exit, clientprofile.DelayRequest{URL: directTestURL, TimeoutMs: exitTimeoutMs})
	if err == nil && fact.Ms <= 0 && fact.Group != "" {
		sampleGroup(ctx, client, &fact)
	}
	return fact, err
}

func resolveFact(ctx context.Context, host Host, name string, now func() time.Time) (DNSFact, error) {
	started := now()
	addrs, err := host.Resolve(ctx, name)
	fact := DNSFact{Host: name, Ms: int(now().Sub(started).Milliseconds())}
	if err != nil {
		return fact, err
	}
	for _, addr := range addrs {
		fact.Addrs = append(fact.Addrs, addr.String())
		fact.FakeIP = fact.FakeIP || fakeIPPool.Contains(addr.Unmap())
	}
	return fact, nil
}

func shorten(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	runes := []rune(text)
	return string(runes[:limit]) + "…"
}
