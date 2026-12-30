package listener

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// repinRepository serves the rows Repin reads and records what it writes.
// Methods Repin does not use stay on the nil embedded interface.
type repinRepository struct {
	Repository
	listeners  []store.ListenerRecord
	nodes      map[string]store.NodeConfigRecord
	candidates []store.GroupNodeCandidate
	writes     []store.ListenerRecord
	deleted    []string
}

func (r *repinRepository) ListListeners(context.Context) ([]store.ListenerRecord, error) {
	return r.listeners, nil
}

func (r *repinRepository) GetNodeConfig(_ context.Context, id string) (store.NodeConfigRecord, error) {
	node, ok := r.nodes[id]
	if !ok {
		return store.NodeConfigRecord{}, store.ErrNotFound
	}
	return node, nil
}

func (r *repinRepository) ListGroupNodeCandidates(context.Context) ([]store.GroupNodeCandidate, error) {
	return r.candidates, nil
}

func (r *repinRepository) UpdateListener(_ context.Context, record store.ListenerRecord, version int) (store.ListenerRecord, error) {
	r.writes = append(r.writes, record)
	for index := range r.listeners {
		if r.listeners[index].ID == record.ID {
			record.Version = version + 1
			r.listeners[index] = record
		}
	}
	return record, nil
}

func latency(ms int) *int { return &ms }

func pinned(id, name, node string, enabled bool) store.ListenerRecord {
	return store.ListenerRecord{ID: id, Name: name, NodeID: node, ProxyGroupID: "group-a", Enabled: enabled, Version: 3}
}

func candidate(id, name, state string, ms *int) store.GroupNodeCandidate {
	return store.GroupNodeCandidate{NodeConfigRecord: store.NodeConfigRecord{ID: id, DisplayName: name, LifecycleState: state}, LastLatencyMS: ms}
}

// The owner's shape: listeners pinned to US nodes a subscription retired,
// one pinned to a JP node with no live JP node left, one disabled, one whose
// node row is gone, and one still healthy.
func ownerShape() *repinRepository {
	return &repinRepository{
		listeners: []store.ListenerRecord{
			pinned("l-a", "pq7965", "node-us-old1", true),
			pinned("l-b", "pp7965", "node-us-old1", true),
			pinned("l-c", "pq7966", "node-us-old2", true),
			pinned("l-d", "harklane-04", "node-jp-old", true),
			pinned("l-e", "probe-resi-01", "node-us-old3", false),
			pinned("l-f", "pq7970", "node-us-live", true),
			pinned("l-g", "ghost", "node-gone", true),
		},
		nodes: map[string]store.NodeConfigRecord{
			"node-us-old1": {ID: "node-us-old1", DisplayName: "🇺🇸 美国 (United States) 33 - xiaohe", LifecycleState: "retired"},
			"node-us-old2": {ID: "node-us-old2", DisplayName: "https 38.28.193.39 [US-66c938]", LifecycleState: "retired"},
			"node-jp-old":  {ID: "node-jp-old", DisplayName: "🇯🇵 日本 (Japan) 63", LifecycleState: "retired"},
			"node-us-old3": {ID: "node-us-old3", DisplayName: "US-208.84.100.209", LifecycleState: "retired"},
		},
		candidates: []store.GroupNodeCandidate{
			candidate("node-us-live", "美国LisaMNZ-rl", "healthy", latency(40)),
			candidate("node-us-fast", "🇺🇸 United States 004", "healthy", latency(90)),
			candidate("node-us-slow", "美国极速07-rl", "healthy", latency(300)),
			candidate("node-us-deg", "🇺🇸 Santa Clara, CA", "degraded", latency(20)),
			candidate("node-us-quar", "🇺🇸 United States 064", "quarantined", latency(5)),
			candidate("node-hk", "🇭🇰 香港 01", "healthy", latency(10)),
		},
	}
}

func TestRepinPlanMovesDeadPinsToLiveNodesOfTheSameRegion(t *testing.T) {
	t.Parallel()
	repository := ownerShape()
	service := &Service{repository: repository, reconciler: &testReconciler{}}

	plan, err := service.RepinPlan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Repin{}
	for _, item := range plan {
		got[item.ListenerName] = item
	}
	if len(plan) != 5 {
		t.Fatalf("plan = %+v, want the five enabled listeners with dead pins", plan)
	}
	if _, listed := got["probe-resi-01"]; listed {
		t.Fatal("a disabled listener is not part of the plan")
	}
	if _, listed := got["pq7970"]; listed {
		t.Fatal("a listener on a live node is not part of the plan")
	}
	// node-us-live is already pinned by pq7970, so the fastest unused healthy US
	// node goes first; a second dead node gets the next one, not the same.
	if got["pp7965"].NewNodeID != "node-us-fast" || got["pq7965"].NewNodeID != "node-us-fast" {
		t.Fatalf("listeners sharing a dead node should share its replacement: %+v %+v", got["pp7965"], got["pq7965"])
	}
	if got["pq7966"].NewNodeID != "node-us-slow" {
		t.Fatalf("a second dead node should get a different healthy node before a degraded one: %+v", got["pq7966"])
	}
	if item := got["harklane-04"]; item.NewNodeID != "" || item.Reason != RepinNoLiveNode || item.Region != "JP" {
		t.Fatalf("no live JP node: %+v", item)
	}
	if item := got["ghost"]; item.OldState != "missing" || item.Reason != RepinRegionUnknown {
		t.Fatalf("a node row that is gone has no region to match: %+v", item)
	}
	if len(repository.writes) != 0 {
		t.Fatal("RepinPlan must not write")
	}
}

func TestRepinPlanFallsBackToUsedThenDegradedNodes(t *testing.T) {
	t.Parallel()
	plan := planRepins(
		[]store.ListenerRecord{pinned("l-1", "a", "old-1", true), pinned("l-2", "b", "old-2", true)},
		map[string]store.NodeConfigRecord{
			"old-1": {ID: "old-1", DisplayName: "🇸🇬 新加坡 01", LifecycleState: "retired"},
			"old-2": {ID: "old-2", DisplayName: "🇸🇬 新加坡 02", LifecycleState: "retired"},
		},
		[]store.GroupNodeCandidate{candidate("sg-deg", "狮城 x", "degraded", latency(50))},
		nil,
	)
	for _, item := range plan {
		if item.NewNodeID != "sg-deg" {
			t.Fatalf("with one live node left every dead pin moves onto it: %+v", plan)
		}
	}
}

func TestRepinWritesThePlanAndAppliesOnce(t *testing.T) {
	t.Parallel()
	repository := ownerShape()
	reconciler := &testReconciler{}
	service := &Service{repository: repository, reconciler: reconciler, now: time.Now}

	if _, err := service.Repin(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	if reconciler.calls != 1 {
		t.Fatalf("Apply calls = %d, want 1", reconciler.calls)
	}
	pins := map[string]string{}
	for _, record := range repository.listeners {
		pins[record.Name] = record.NodeID
	}
	want := map[string]string{
		"pq7965": "node-us-fast", "pp7965": "node-us-fast", "pq7966": "node-us-slow",
		"harklane-04": "node-jp-old", "probe-resi-01": "node-us-old3", "pq7970": "node-us-live", "ghost": "node-gone",
	}
	for name, node := range want {
		if pins[name] != node {
			t.Fatalf("%s pinned to %q, want %q (all: %v)", name, pins[name], node, pins)
		}
	}
}

func TestRepinRestoresEveryPinWhenTheApplyFails(t *testing.T) {
	t.Parallel()
	repository := ownerShape()
	service := &Service{repository: repository, reconciler: &failingReconciler{err: errors.New("mihomo refused the document")}, now: time.Now}

	if _, err := service.Repin(context.Background(), nil); !errors.Is(err, ErrApplyFailed) {
		t.Fatalf("err = %v, want ErrApplyFailed", err)
	}
	for _, record := range repository.listeners {
		if want := ownerPin(record.Name); record.NodeID != want {
			t.Fatalf("%s left on %q after a failed apply, want %q", record.Name, record.NodeID, want)
		}
	}
}

func ownerPin(name string) string {
	for _, record := range ownerShape().listeners {
		if record.Name == name {
			return record.NodeID
		}
	}
	return ""
}

func (r *repinRepository) DeleteListener(_ context.Context, id string, _ int) error {
	for index := range r.listeners {
		if r.listeners[index].ID == id {
			r.deleted = append(r.deleted, id)
			r.listeners = append(r.listeners[:index], r.listeners[index+1:]...)
			return nil
		}
	}
	return store.ErrNotFound
}

func TestRepinOnlyMovesTheSelectedListeners(t *testing.T) {
	t.Parallel()
	repository := ownerShape()
	reconciler := &testReconciler{}
	service := &Service{repository: repository, reconciler: reconciler, now: time.Now}

	moved, err := service.Repin(context.Background(), []string{"l-c"})
	if err != nil {
		t.Fatal(err)
	}
	if len(moved) != 1 || moved[0].ListenerID != "l-c" || reconciler.calls != 1 {
		t.Fatalf("moved = %+v, applies = %d", moved, reconciler.calls)
	}
	for _, record := range repository.listeners {
		want := ownerPin(record.Name)
		if record.ID == "l-c" {
			want = "node-us-slow"
		}
		if record.NodeID != want {
			t.Fatalf("%s on %q, want %q", record.Name, record.NodeID, want)
		}
	}
}

func TestRepinWithAnEmptySelectionChangesNothing(t *testing.T) {
	t.Parallel()
	repository := ownerShape()
	reconciler := &testReconciler{}
	service := &Service{repository: repository, reconciler: reconciler, now: time.Now}

	if _, err := service.Repin(context.Background(), []string{}); err != nil {
		t.Fatal(err)
	}
	if len(repository.writes) != 0 || reconciler.calls != 0 {
		t.Fatalf("writes = %d, applies = %d", len(repository.writes), reconciler.calls)
	}
}

func TestDeleteWithheldDeletesOnlyPinsWithoutAReplacement(t *testing.T) {
	t.Parallel()
	repository := ownerShape()
	reconciler := &testReconciler{}
	service := &Service{repository: repository, reconciler: reconciler, now: time.Now}

	if _, err := service.DeleteWithheld(context.Background(), []string{"l-d", "l-a"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v: l-a can still be repinned, the whole request is refused", err)
	}
	if len(repository.deleted) != 0 || reconciler.calls != 0 {
		t.Fatal("a refused request deletes nothing")
	}
	if _, err := service.DeleteWithheld(context.Background(), []string{"l-f"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v: a listener on a live node is never deleted here", err)
	}
	deleted, err := service.DeleteWithheld(context.Background(), []string{"l-d", "l-g"})
	if err != nil {
		t.Fatal(err)
	}
	if len(deleted) != 2 || len(repository.deleted) != 2 || reconciler.calls != 1 {
		t.Fatalf("deleted = %+v, store = %v, applies = %d", deleted, repository.deleted, reconciler.calls)
	}
}
