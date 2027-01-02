package node

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// fakeSources is a worker-backed residential source: every node of channel
// "chan-1" is deletable at its source, and one delete removes the worker.
type fakeSources struct {
	mu      sync.Mutex
	deletes []string
	err     error
}

func (f *fakeSources) DescribeSource(_ context.Context, origin, originRef string) (SourceTarget, error) {
	if originRef == "chan-1" {
		return SourceTarget{Kind: SourceKindCFWorker, Deletable: true, Ref: "prov-1"}, nil
	}
	return SourceTarget{Kind: SourceKindResidential}, nil
}

func (f *fakeSources) DeleteSource(_ context.Context, node SourceNode, target SourceTarget) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, target.Ref+"/"+node.NodeID)
	return "worker deleted", f.err
}

func residentialNode(t *testing.T, ctx context.Context, database *store.Store, channel, fingerprint string, failures int) string {
	t.Helper()
	id, err := database.UpsertResidentialSessionNode(ctx, channel, store.ResidentialSessionNode{
		ID: "node-" + fingerprint, Fingerprint: fingerprint, DisplayName: fingerprint, Protocol: "http",
		CanonicalConfigEncrypted: []byte{0},
	}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < failures; attempt++ {
		if _, err := database.RecordNodeQualityResult(ctx, store.NodeQualityResult{
			NodeID: id, CheckedAt: time.Now(), TestURL: "http://example.invalid", ErrorCode: "connect_failed",
		}); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func cleanupService(t *testing.T) (context.Context, *store.Store, *Service, *fakeSources) {
	t.Helper()
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	service, err := NewService(database)
	if err != nil {
		t.Fatal(err)
	}
	sources := &fakeSources{}
	service.SetSourceResolver(sources)
	later := time.Now().Add(73 * time.Hour)
	service.now = func() time.Time { return later }
	return ctx, database, service, sources
}

func resultFor(result CleanupResult, nodeID string) CleanupEntryResult {
	for _, item := range result.Items {
		if item.NodeID == nodeID {
			return item
		}
	}
	return CleanupEntryResult{}
}

// A confirm re-checks each entry, deletes opted-in sources once per worker,
// tombstones the rest, and cannot be replayed; undo brings a node back.
func TestConfirmCleanupAppliesPlanOnce(t *testing.T) {
	ctx, database, service, sources := cleanupService(t)
	first := residentialNode(t, ctx, database, "chan-1", "fp-a", 5)
	second := residentialNode(t, ctx, database, "chan-1", "fp-b", 5)
	recovered := residentialNode(t, ctx, database, "chan-2", "fp-c", 5)
	referenced := residentialNode(t, ctx, database, "chan-2", "fp-d", 5)
	residentialNode(t, ctx, database, "chan-2", "fp-alive", 0)

	plan, err := service.CreateCleanupPlan(ctx, CleanupCriteria{})
	if err != nil || plan.PlanID == "" || plan.ExpiresAt == nil || plan.Removable != 4 {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	for _, item := range plan.Items {
		wantDeletable := item.NodeID == first || item.NodeID == second
		if item.SourceDeletable != wantDeletable || item.Origin != OriginResidential {
			t.Fatalf("item %s source = %+v deletable %v", item.NodeID, item.Source, item.SourceDeletable)
		}
	}
	if _, err := service.ConfirmCleanup(ctx, plan.PlanID, CleanupConfirmRequest{}); !errors.Is(err, ErrCleanupNotConfirmed) {
		t.Fatalf("unconfirmed error = %v", err)
	}
	if _, err := service.ConfirmCleanup(ctx, plan.PlanID, CleanupConfirmRequest{Confirm: true, NodeIDs: []string{"nope"}}); !errors.Is(err, ErrCleanupUnknownEntry) {
		t.Fatalf("unknown entry error = %v", err)
	}
	if _, err := service.ConfirmCleanup(ctx, "cp-missing", CleanupConfirmRequest{Confirm: true}); !errors.Is(err, ErrCleanupPlanNotFound) {
		t.Fatalf("missing plan error = %v", err)
	}

	// Between plan and confirm: one node answers a probe, a group names another.
	if _, err := database.RecordNodeQualityResult(ctx, store.NodeQualityResult{NodeID: recovered, CheckedAt: time.Now(), Success: true, TestURL: "http://example.invalid"}); err != nil {
		t.Fatal(err)
	}
	service.SetReferenceLister(fakeReferences{referenced: {"group-x"}})

	result, err := service.ConfirmCleanup(ctx, plan.PlanID, CleanupConfirmRequest{
		Confirm: true, SourceDelete: []string{first, second, recovered},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Deleted != 2 || result.Skipped != 2 || result.SourceDeleted != 2 || len(sources.deletes) != 1 {
		t.Fatalf("result = %+v, source deletes %v", result, sources.deletes)
	}
	if got := resultFor(result, first); got.Local != CleanupLocalDeleted || got.Source != CleanupSourceDeleted || got.SourceKind != SourceKindCFWorker {
		t.Fatalf("first = %+v", got)
	}
	if got := resultFor(result, recovered); got.Local != CleanupLocalSkipRecovered || got.Source != CleanupSourceSkippedWithNode {
		t.Fatalf("recovered = %+v", got)
	}
	if got := resultFor(result, referenced); got.Local != CleanupLocalSkipReferenced || got.Source != CleanupSourceNotRequested {
		t.Fatalf("referenced = %+v", got)
	}
	if _, err := database.GetNode(ctx, first); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("first still there: %v", err)
	}
	if _, err := database.GetNode(ctx, recovered); err != nil {
		t.Fatalf("recovered node deleted: %v", err)
	}
	if _, err := service.ConfirmCleanup(ctx, plan.PlanID, CleanupConfirmRequest{Confirm: true}); !errors.Is(err, ErrCleanupPlanExpired) {
		t.Fatalf("replay error = %v, want expired", err)
	}

	tombstones, err := service.Tombstones(ctx, 10, 0)
	if err != nil || len(tombstones) != 2 || tombstones[0].SourceResult != "deleted: worker deleted" {
		t.Fatalf("tombstones = %+v, %v", tombstones, err)
	}
	restored, err := service.RestoreTombstone(ctx, first)
	if err != nil || !restored.Restored {
		t.Fatalf("restore = %+v, %v", restored, err)
	}
	if _, err := service.RestoreTombstone(ctx, first); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second restore error = %v", err)
	}
}

// A plan past its ten minutes is refused; a failed source delete still lets
// the local delete go through, and an unsupported source is reported as such.
func TestConfirmCleanupExpiryAndSourceFailures(t *testing.T) {
	ctx, database, service, sources := cleanupService(t)
	worker := residentialNode(t, ctx, database, "chan-1", "fp-a", 5)
	gateway := residentialNode(t, ctx, database, "chan-2", "fp-b", 5)

	stale, err := service.CreateCleanupPlan(ctx, CleanupCriteria{})
	if err != nil {
		t.Fatal(err)
	}
	base := service.now()
	service.now = func() time.Time { return base.Add(CleanupPlanTTL) }
	if _, err := service.ConfirmCleanup(ctx, stale.PlanID, CleanupConfirmRequest{Confirm: true}); !errors.Is(err, ErrCleanupPlanExpired) {
		t.Fatalf("expired error = %v", err)
	}

	plan, err := service.CreateCleanupPlan(ctx, CleanupCriteria{})
	if err != nil {
		t.Fatal(err)
	}
	sources.err = errors.New("cloudflare said no")
	result, err := service.ConfirmCleanup(ctx, plan.PlanID, CleanupConfirmRequest{Confirm: true, SourceDelete: []string{worker, gateway}})
	if err != nil {
		t.Fatal(err)
	}
	if got := resultFor(result, worker); got.Local != CleanupLocalDeleted || got.Source != CleanupSourceFailed || got.Error == "" {
		t.Fatalf("worker = %+v", got)
	}
	if got := resultFor(result, gateway); got.Local != CleanupLocalDeleted || got.Source != CleanupSourceUnsupported {
		t.Fatalf("gateway = %+v", got)
	}
}
