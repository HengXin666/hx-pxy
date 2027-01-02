package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func refreshWith(t *testing.T, ctx context.Context, database *Store, snapshotID string, at time.Time, nodes ...NodeImportRecord) {
	t.Helper()
	if err := database.CommitParsedSubscriptionSnapshot(ctx, SubscriptionSnapshotRecord{
		ID: snapshotID, SubscriptionID: "sub", ContentHash: "hash-" + snapshotID, FetchedAt: at,
		NodeCount: len(nodes), NextRefreshAt: at.Add(time.Hour), CreatedAt: at,
	}, nodes); err != nil {
		t.Fatalf("refresh %s: %v", snapshotID, err)
	}
}

// A tombstoned node stays gone through subscription refreshes; undo brings it
// back under its old id, and the next refresh links it again.
func TestNodeTombstoneSurvivesRefreshAndUndoes(t *testing.T) {
	ctx := context.Background()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	seedClassedSource(t, ctx, database, "sub", SourceClassSubscription)
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)

	facts, err := database.NodeCleanupFacts(ctx, []string{"sub-node", "missing"})
	if err != nil || facts["sub-node"].Origin != "subscription" || len(facts["sub-node"].ListenerIDs) != 0 || len(facts) != 1 {
		t.Fatalf("facts = %+v, %v", facts, err)
	}
	record, err := database.TombstoneNode(ctx, "sub-node", "probe_failed", "cp-1", now)
	if err != nil || record.Fingerprint != "fp-sub" {
		t.Fatalf("TombstoneNode = %+v, %v", record, err)
	}
	if _, err := database.GetNode(ctx, "sub-node"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("node still there: %v", err)
	}
	if _, err := database.TombstoneNode(ctx, "sub-node", "probe_failed", "cp-1", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second tombstone error = %v, want ErrNotFound", err)
	}
	if err := database.SetNodeTombstoneSourceResult(ctx, "sub-node", "unsupported"); err != nil {
		t.Fatal(err)
	}

	imported := NodeImportRecord{ID: "fresh-id", Fingerprint: "fp-sub", DisplayName: "n", Protocol: "http",
		CanonicalConfigEncrypted: []byte{0}, SourceName: "src"}
	refreshWith(t, ctx, database, "snap-2", now.Add(time.Minute), imported)
	if count, err := database.CountNodes(ctx, NodeFilter{}); err != nil || count != 0 {
		t.Fatalf("refresh revived the tombstoned node: count %d, %v", count, err)
	}
	tombstones, err := database.ListNodeTombstones(ctx, 10, 0)
	if err != nil || len(tombstones) != 1 || tombstones[0].PlanID != "cp-1" || tombstones[0].SourceResult != "unsupported" {
		t.Fatalf("tombstones = %+v, %v", tombstones, err)
	}

	restored, err := database.RestoreNodeTombstone(ctx, "sub-node", now.Add(2*time.Minute))
	if err != nil || !restored {
		t.Fatalf("RestoreNodeTombstone = %v, %v", restored, err)
	}
	node, err := database.GetNode(ctx, "sub-node")
	if err != nil || node.LifecycleState != "candidate" || node.ConsecutiveProbeFailures != 0 {
		t.Fatalf("restored node = %+v, %v", node, err)
	}
	refreshWith(t, ctx, database, "snap-3", now.Add(3*time.Minute), imported)
	if node, err = database.GetNode(ctx, "sub-node"); err != nil || node.SourceCount != 1 {
		t.Fatalf("refresh after undo = %+v, %v; want linked under the old id", node, err)
	}
	if _, err := database.RestoreNodeTombstone(ctx, "sub-node", now); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second restore error = %v, want ErrNotFound", err)
	}
}

// Undo after the source re-created the fingerprint only drops the tombstone.
func TestNodeTombstoneRestoreKeepsReappearedNode(t *testing.T) {
	ctx := context.Background()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	seedClassedSource(t, ctx, database, "sub", SourceClassSubscription)
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	if _, err := database.TombstoneNode(ctx, "sub-node", "retired", "", now); err != nil {
		t.Fatal(err)
	}
	if _, err := database.db.ExecContext(ctx, `
INSERT INTO nodes(id, fingerprint, display_name, protocol, canonical_config_encrypted, lifecycle_state, first_seen_at, last_seen_at, version)
VALUES ('other-id', 'fp-sub', 'n', 'http', X'00', 'candidate', ?, ?, 1)`, now.Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	restored, err := database.RestoreNodeTombstone(ctx, "sub-node", now)
	if err != nil || restored {
		t.Fatalf("RestoreNodeTombstone = %v, %v; want false", restored, err)
	}
	if tombstones, _ := database.ListNodeTombstones(ctx, 10, 0); len(tombstones) != 0 {
		t.Fatalf("tombstone kept: %+v", tombstones)
	}
}
