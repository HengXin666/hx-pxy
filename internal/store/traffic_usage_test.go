package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// last_used_at follows connections, not flushes: an idle flush that only
// refreshes updated_at must not make a listener look used.
func TestListenerLastUsedMovesOnlyWithConnections(t *testing.T) {
	ctx := context.Background()
	storage, err := Open(ctx, filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	used := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	write := func(at time.Time, id string, up, connections, active int64) {
		t.Helper()
		if err := storage.WriteTraffic(ctx, []TrafficWrite{{ResourceType: TrafficResourceListener, ResourceID: id,
			BucketStart: at, Granularity: time.Minute, UploadBytes: up, ConnectionCount: connections, ActiveConnections: active}}, at); err != nil {
			t.Fatal(err)
		}
	}
	write(used, "l-a", 100, 1, 1)
	write(used.Add(time.Minute), "l-a", 0, 0, 0)
	write(used.Add(24*time.Hour), "l-b", 0, 0, 0)
	records, err := storage.ListListenerUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("records = %+v", records)
	}
	if a := records[0]; a.ListenerID != "l-a" || !a.LastUsedAt.Equal(used) || a.UploadBytes != 100 || a.ConnectionCount != 1 {
		t.Fatalf("l-a = %+v, want last used at %s", a, used)
	}
	if b := records[1]; b.ListenerID != "l-b" || !b.LastUsedAt.IsZero() {
		t.Fatalf("l-b = %+v, want never used", b)
	}
	since, err := storage.SharedMemberTrackingSince(ctx)
	if err != nil || since.IsZero() || time.Since(since) > time.Minute {
		t.Fatalf("tracking since = %s, %v; want the fresh database's migration time", since, err)
	}
}

// Upgrading keeps every counter and backfills last_used_at from updated_at
// for rows that already counted a connection.
func TestTrafficLastUsedMigrationBackfills(t *testing.T) {
	ctx := context.Background()
	storage, err := Open(ctx, filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer storage.Close()
	if _, err := storage.db.ExecContext(ctx, `
INSERT INTO traffic_totals(resource_type, resource_id, upload_bytes, download_bytes, connection_count, active_connections, updated_at)
VALUES ('listener', 'old-used', 5, 6, 2, 0, '2026-11-01T00:00:00Z'), ('listener', 'old-idle', 0, 0, 0, 0, '2026-11-02T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.db.ExecContext(ctx, `UPDATE traffic_totals SET last_used_at = ''`); err != nil {
		t.Fatal(err)
	}
	var sql string
	for _, m := range migrations {
		if m.name == TrafficLastUsedMigration {
			sql = m.sql
		}
	}
	// Re-run only the backfill statement: the column already exists on a fresh store.
	if _, err := storage.db.ExecContext(ctx, sql[len("ALTER TABLE traffic_totals ADD COLUMN last_used_at TEXT NOT NULL DEFAULT '';\n"):]); err != nil {
		t.Fatal(err)
	}
	records, err := storage.ListListenerUsage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"old-used": "2026-11-01T00:00:00Z", "old-idle": ""}
	for _, record := range records {
		got := ""
		if !record.LastUsedAt.IsZero() {
			got = record.LastUsedAt.UTC().Format(time.RFC3339)
		}
		if got != want[record.ListenerID] {
			t.Fatalf("%s last used = %q, want %q", record.ListenerID, got, want[record.ListenerID])
		}
	}
	if records[1].UploadBytes != 5 || records[1].ConnectionCount != 2 {
		t.Fatalf("counters changed: %+v", records[1])
	}
}
