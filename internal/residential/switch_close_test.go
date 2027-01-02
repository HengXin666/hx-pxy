package residential

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// nowSelector is a data plane group table the switch close path can read the
// current member of, with a connection table for its controller.
type nowSelector struct {
	mu     sync.Mutex
	now    map[string]string
	table  []switchclose.Conn
	closed []string
}

func (s *nowSelector) SelectProxy(_ context.Context, group, member string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.now[group] = member
	return nil
}
func (s *nowSelector) GroupNow(_ context.Context, group string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.now[group], nil
}
func (s *nowSelector) Connections(context.Context) ([]switchclose.Conn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.table), nil
}
func (s *nowSelector) CloseConnection(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = append(s.closed, id)
	return nil
}
func (s *nowSelector) MemberAlive(context.Context, string) (bool, error) { return true, nil }

// A rotation selected through the switch close path (as cmd/hx-pxyd wires
// it) closes the connections still on the session it left and keeps the
// ones already on the new session.
func TestRotationClosesConnectionsOnTheSessionItLeft(t *testing.T) {
	t.Parallel()
	dataplane := &nowSelector{now: map[string]string{}}
	selecting := switchclose.Selecting{
		Closer: switchclose.New(dataplane), Selector: dataplane, Now: dataplane.GroupNow, Reason: switchclose.ReasonResidential,
	}
	harness := newHarness(t, WithSelector(selecting))
	ctx := context.Background()
	provider := harness.createProvider(t)
	channel, err := harness.service.CreateChannel(ctx, CreateChannelRequest{
		Name: "rotating", ProviderID: provider.ID, Mode: ModeSticky,
		PublicEndpoint: managedPublicEndpoint(),
	})
	if err != nil {
		t.Fatal(err)
	}
	record, err := harness.store.GetResidentialChannel(ctx, channel.ID)
	if err != nil {
		t.Fatal(err)
	}
	group, err := harness.store.GetProxyGroup(ctx, record.ProxyGroupID)
	if err != nil {
		t.Fatal(err)
	}
	// Sticky channels allocate per client session now; seed the channel
	// pool a channel rotation walks, as older channels hold one.
	providerRecord, err := harness.store.GetResidentialProvider(ctx, record.ProviderID)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := harness.service.providerCredentials(providerRecord)
	if err != nil {
		t.Fatal(err)
	}
	regions, err := normalizeRegionSelection(record.RegionMode, record.Region, parseRegionList(record.RandomRegions))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := harness.service.materializePool(ctx, record.ID, record.Name, harness.service.providerFromRecord(providerRecord), credentials, regions, 3); err != nil {
		t.Fatal(err)
	}
	pool, err := harness.store.ListResidentialSessionNodes(ctx, record.ID)
	if err != nil || len(pool) < 2 {
		t.Fatalf("pool %d, %v", len(pool), err)
	}
	first, second := nodeProxyName(pool[0].Fingerprint), nodeProxyName(pool[1].Fingerprint)
	dataplane.mu.Lock()
	dataplane.now[group.Name] = first
	dataplane.table = []switchclose.Conn{
		{ID: "old", Chains: []string{first, group.Name}},
		{ID: "new", Chains: []string{second, group.Name}},
	}
	dataplane.mu.Unlock()
	if _, err := harness.service.RotateChannel(ctx, channel.ID); err != nil {
		t.Fatal(err)
	}
	dataplane.mu.Lock()
	defer dataplane.mu.Unlock()
	if dataplane.now[group.Name] != second || !slices.Equal(dataplane.closed, []string{"old"}) {
		t.Fatalf("now %q closed %v, want %q and only old", dataplane.now[group.Name], dataplane.closed, second)
	}
}
