package mihomo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

type fakeRuleTable struct {
	mu     sync.Mutex
	rules  []fibRule
	denied bool
	adds   int
}

func (f *fakeRuleTable) List(context.Context) ([]fibRule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.rules), nil
}

func (f *fakeRuleTable) Add(_ context.Context, rule fibRule) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.denied {
		return fmt.Errorf("%w: operation not permitted", errRoutePermission)
	}
	f.adds++
	f.rules = append(f.rules, rule)
	return nil
}

func (f *fakeRuleTable) Del(_ context.Context, rule fibRule) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.denied {
		return fmt.Errorf("%w: operation not permitted", errRoutePermission)
	}
	f.rules = slices.DeleteFunc(f.rules, func(existing fibRule) bool { return existing == rule })
	return nil
}

func (f *fakeRuleTable) ourDsts() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, rule := range f.rules {
		if rule.ours() {
			out = append(out, rule.Dst.String())
		}
	}
	slices.Sort(out)
	return out
}

// fakeDNS answers each domain from a map; a missing domain is a failed query.
type fakeDNS struct {
	mu      sync.Mutex
	answers map[string][]string
}

func (f *fakeDNS) set(domain string, addrs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if addrs == nil {
		delete(f.answers, domain)
		return
	}
	f.answers[domain] = addrs
}

func (f *fakeDNS) resolve(_ context.Context, domain string) ([]netip.Addr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	raw, ok := f.answers[domain]
	if !ok {
		return nil, errors.New("data plane not running")
	}
	out := make([]netip.Addr, 0, len(raw))
	for _, value := range raw {
		out = append(out, netip.MustParseAddr(value))
	}
	return out, nil
}

type bypassClock struct{ now time.Time }

func newTestKeeper(t *testing.T, table ruleTable, dns *fakeDNS, statePath string, clock *bypassClock) *tunBypassKeeper {
	t.Helper()
	keeper := newTUNBypassKeeper(table, dns.resolve, statePath, slog.New(slog.NewTextHandler(io.Discard, nil)))
	keeper.now = func() time.Time { return clock.now }
	return keeper
}

const wetype = "wetype.weixin.qq.com"

func TestTUNBypassKeeperAddsRulesForResolvedAddresses(t *testing.T) {
	table := &fakeRuleTable{}
	dns := &fakeDNS{answers: map[string][]string{wetype: {"203.0.113.10", "2001:db8::10", "198.18.0.7", "10.1.1.1"}}}
	clock := &bypassClock{now: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)}
	keeper := newTestKeeper(t, table, dns, filepath.Join(t.TempDir(), tunBypassStateFile), clock)
	if reason := keeper.step(context.Background(), []string{wetype}); reason != "" {
		t.Fatalf("reason = %q", reason)
	}
	if got, want := table.ourDsts(), []string{"2001:db8::10/128", "203.0.113.10/32"}; !slices.Equal(got, want) {
		t.Fatalf("rules = %v, want %v (fake-ip and private answers skipped)", got, want)
	}
	for _, rule := range table.rules {
		if rule.Table != tunBypassMainTable || rule.Priority != tunBypassRulePriority {
			t.Fatalf("rule = %+v, want lookup main at %d", rule, tunBypassRulePriority)
		}
	}
	adds := table.adds
	keeper.step(context.Background(), []string{wetype})
	if table.adds != adds {
		t.Fatalf("a second step with the same answers added %d rules", table.adds-adds)
	}
}

func TestTUNBypassKeeperKeepsAddressesAcrossRestartAndRotation(t *testing.T) {
	table := &fakeRuleTable{}
	dns := &fakeDNS{answers: map[string][]string{wetype: {"203.0.113.10"}}}
	statePath := filepath.Join(t.TempDir(), tunBypassStateFile)
	clock := &bypassClock{now: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)}
	newTestKeeper(t, table, dns, statePath, clock).step(context.Background(), []string{wetype})

	// hx-pxyd restarts while Mihomo is not answering yet and the answer has
	// rotated meanwhile: the address from before the restart stays routed.
	dns.set(wetype)
	clock.now = clock.now.Add(time.Hour)
	restarted := newTestKeeper(t, table, dns, statePath, clock)
	restarted.step(context.Background(), []string{wetype})
	if got := table.ourDsts(); !slices.Equal(got, []string{"203.0.113.10/32"}) {
		t.Fatalf("after restart rules = %v", got)
	}
	dns.set(wetype, "203.0.113.20")
	restarted.step(context.Background(), []string{wetype})
	if got, want := table.ourDsts(), []string{"203.0.113.10/32", "203.0.113.20/32"}; !slices.Equal(got, want) {
		t.Fatalf("after rotation rules = %v, want both", got)
	}

	// 24 hours after the last answer that carried it, an address goes.
	clock.now = clock.now.Add(tunBypassRetention - time.Minute)
	restarted.step(context.Background(), []string{wetype})
	if got, want := table.ourDsts(), []string{"203.0.113.20/32"}; !slices.Equal(got, want) {
		t.Fatalf("after expiry rules = %v, want %v", got, want)
	}
}

func TestTUNBypassKeeperNeverTouchesForeignRules(t *testing.T) {
	foreign := []fibRule{
		{Dst: netip.MustParsePrefix("203.0.113.10/32"), Priority: 9000, Protocol: 4, Table: 2022},
		{Dst: netip.MustParsePrefix("198.51.100.1/32"), Priority: tunBypassRulePriority, Protocol: 4, Table: tunBypassMainTable},
		{Dst: netip.MustParsePrefix("198.51.100.2/32"), Priority: 100, Protocol: tunBypassRuleProtocol, Table: tunBypassMainTable},
	}
	stale := fibRule{Dst: netip.MustParsePrefix("192.0.2.9/32"), Priority: tunBypassRulePriority,
		Protocol: tunBypassRuleProtocol, Table: tunBypassMainTable}
	table := &fakeRuleTable{rules: append(slices.Clone(foreign), stale)}
	dns := &fakeDNS{answers: map[string][]string{}}
	clock := &bypassClock{now: time.Now()}
	newTestKeeper(t, table, dns, filepath.Join(t.TempDir(), tunBypassStateFile), clock).step(context.Background(), nil)
	if !slices.Equal(table.rules, foreign) {
		t.Fatalf("rules = %+v, want only the foreign ones left untouched", table.rules)
	}
}

func TestTUNBypassKeeperReportsMissingCapability(t *testing.T) {
	table := &fakeRuleTable{denied: true}
	dns := &fakeDNS{answers: map[string][]string{wetype: {"203.0.113.10"}}}
	clock := &bypassClock{now: time.Now()}
	keeper := newTestKeeper(t, table, dns, filepath.Join(t.TempDir(), tunBypassStateFile), clock)
	if reason := keeper.step(context.Background(), []string{wetype}); reason != clientprofile.TUNReasonNoCapability {
		t.Fatalf("reason = %q, want no_capability", reason)
	}
	table.denied = false
	if reason := keeper.step(context.Background(), []string{wetype}); reason != "" {
		t.Fatalf("reason after the capability arrived = %q", reason)
	}
}

func TestTUNBypassKeeperWaitsForFirstApply(t *testing.T) {
	stale := fibRule{Dst: netip.MustParsePrefix("203.0.113.10/32"), Priority: tunBypassRulePriority,
		Protocol: tunBypassRuleProtocol, Table: tunBypassMainTable}
	table := &fakeRuleTable{rules: []fibRule{stale}}
	dns := &fakeDNS{answers: map[string][]string{wetype: {"203.0.113.20"}}}
	keeper := newTestKeeper(t, table, dns, filepath.Join(t.TempDir(), tunBypassStateFile), &bypassClock{now: time.Now()})
	shared := &tunBypassShared{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- keeper.run(ctx, shared, 5*time.Millisecond) }()
	time.Sleep(30 * time.Millisecond)
	if got := table.ourDsts(); !slices.Equal(got, []string{"203.0.113.10/32"}) {
		t.Fatalf("before the first apply rules = %v, want the old rules untouched", got)
	}
	shared.publish([]string{wetype})
	deadline := time.Now().Add(2 * time.Second)
	for !slices.Equal(table.ourDsts(), []string{"203.0.113.20/32"}) {
		if time.Now().After(deadline) {
			t.Fatalf("after apply rules = %v", table.ourDsts())
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
