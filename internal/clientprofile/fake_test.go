package clientprofile

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// fakeDataplane records what the service asked of the data plane and
// composes the service's own document on apply, like the real compiler.
type fakeDataplane struct {
	mu        sync.Mutex
	service   *Service
	applies   int
	validated []Document
	applied   []Document
	applyErr  error
	// applyHook runs at the start of each ApplyClient; nil runs nothing
	applyHook  func(ctx context.Context) error
	validate   func(Document) error
	selections map[string]string
	tun        TUNAvailability
	groups     []Group // when set, ClientGroups answers these
	delays     map[string]int
	rules      []Rule
	providers  []RuleProvider
	refreshed  []string
	// connections answers Connections; closed records CloseConnection ids
	// (the switch close path runs on both, switchControllerFor)
	connections []Connection
	closed      []string
	// proxyDelays overrides ProxyDelay's 42 per proxy name (0 = timeout)
	proxyDelays map[string]int
	// proxyDelayHook, when set, answers ProxyDelay without the fake's lock
	proxyDelayHook func(ctx context.Context, proxy string) (int, error)
	dnsAnswers     []string
	// connectionLog answers OpenConnectionLog; nil is a stream that will not open
	connectionLog func(context.Context) (ConnectionLogReader, error)
	// tunFact and stopped shape ClientStatus (R13 tun.active)
	tunFact DataplaneTUN
	stopped bool
	// ports and coexist shape ClientStatus (the ports it really serves)
	ports   DataplanePorts
	coexist string
}

func newFakeDataplane() *fakeDataplane {
	return &fakeDataplane{selections: map[string]string{}, tun: TUNAvailability{Available: true}}
}

func (f *fakeDataplane) ApplyClient(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applies++
	if f.applyHook != nil {
		if err := f.applyHook(ctx); err != nil {
			return err
		}
	}
	if f.applyErr != nil {
		return f.applyErr
	}
	document, err := f.service.ClientDocument(ctx)
	if err != nil {
		return err
	}
	f.applied = append(f.applied, document)
	return nil
}

func (f *fakeDataplane) ValidateClient(_ context.Context, document Document) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.validated = append(f.validated, document)
	if f.validate != nil {
		return f.validate(document)
	}
	return nil
}

func (f *fakeDataplane) ClientStatus() DataplaneStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	return DataplaneStatus{Running: !f.stopped, Version: "test", TUN: f.tunFact, Ports: f.ports, Coexist: f.coexist}
}
func (f *fakeDataplane) TUNAvailability(context.Context) TUNAvailability {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tun
}

func (f *fakeDataplane) ClientGroupNow(ctx context.Context, group string) (string, error) {
	groups, err := f.ClientGroups(ctx)
	if err != nil {
		return "", err
	}
	for _, candidate := range groups {
		if candidate.Name == group {
			return candidate.Now, nil
		}
	}
	return "", ErrNotFound
}

func (f *fakeDataplane) ClientGroups(context.Context) ([]Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.groups != nil {
		groups := append([]Group(nil), f.groups...)
		for index := range groups {
			if now, chosen := f.selections[groups[index].Name]; chosen {
				groups[index].Now = now
			}
		}
		return groups, nil
	}
	if len(f.applied) == 0 {
		return nil, nil
	}
	last := f.applied[len(f.applied)-1]
	groups := make([]Group, 0)
	for _, entry := range asList(last.Config["proxy-groups"]) {
		name := itemName(entry)
		groups = append(groups, Group{Name: name, Type: "select", Now: f.selections[name]})
	}
	return groups, nil
}

func (f *fakeDataplane) SelectProxy(_ context.Context, group, proxy string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.selections[group] = proxy
	return nil
}

func (f *fakeDataplane) GroupDelay(context.Context, string, string, time.Duration) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	result := map[string]int{}
	for name, delay := range f.delays {
		result[name] = delay
	}
	return result, nil
}
func (f *fakeDataplane) ProxyDelay(ctx context.Context, proxy, _ string, _ time.Duration) (int, error) {
	if hook := f.proxyDelayHook; hook != nil {
		return hook(ctx, proxy)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if delay, set := f.proxyDelays[proxy]; set {
		return delay, nil
	}
	return 42, nil
}
func (f *fakeDataplane) Connections(context.Context) (ConnectionsSnapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return ConnectionsSnapshot{Items: append([]Connection(nil), f.connections...)}, nil
}
func (f *fakeDataplane) DNSQuery(context.Context, string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.dnsAnswers...), nil
}
func (f *fakeDataplane) ControllerPing(context.Context) (string, error) { return "test", nil }
func (f *fakeDataplane) OpenConnectionLog(ctx context.Context) (ConnectionLogReader, error) {
	f.mu.Lock()
	open := f.connectionLog
	f.mu.Unlock()
	if open == nil {
		return nil, errors.New("no log stream")
	}
	return open(ctx)
}
func (f *fakeDataplane) CloseConnection(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, id)
	return nil
}
func (f *fakeDataplane) CloseConnections(context.Context) error      { return nil }
func (f *fakeDataplane) ClientRules(context.Context) ([]Rule, error) { return f.rules, nil }

func (f *fakeDataplane) closedIDs() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(slices.Values(f.closed))
}

// fakeSwitchController is the switch close path's controller over the fake
// data plane, as mihomo.Manager.SwitchController is over the real one.
type fakeSwitchController struct{ dataplane *fakeDataplane }

func (c fakeSwitchController) Connections(ctx context.Context) ([]switchclose.Conn, error) {
	snapshot, err := c.dataplane.Connections(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]switchclose.Conn, 0, len(snapshot.Items))
	for _, item := range snapshot.Items {
		out = append(out, switchclose.Conn{ID: item.ID, Chains: item.Chains, Start: item.Start})
	}
	return out, nil
}
func (c fakeSwitchController) CloseConnection(ctx context.Context, id string) error {
	return c.dataplane.CloseConnection(ctx, id)
}
func (c fakeSwitchController) MemberAlive(ctx context.Context, name string) (bool, error) {
	delay, err := c.dataplane.ProxyDelay(ctx, name, "", 0)
	return delay > 0, err
}
func (f *fakeDataplane) RuleProviders(context.Context) ([]RuleProvider, error) {
	return append([]RuleProvider(nil), f.providers...), nil
}
func (f *fakeDataplane) RefreshRuleProvider(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, provider := range f.providers {
		if provider.Name == name {
			f.refreshed = append(f.refreshed, name)
			return nil
		}
	}
	return ErrNotFound
}

func newTestService(t *testing.T, options ...Option) (*Service, *fakeDataplane, *store.Store) {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	dataplane := newFakeDataplane()
	service, err := NewService(database, box, append([]Option{WithDataplane(dataplane)}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	dataplane.service = service
	service.SetSwitchCloser(switchclose.New(fakeSwitchController{dataplane}, switchclose.WithMode(service.SwitchCloseMode)))
	return service, dataplane, database
}
