package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func latestVersion() int { return migrations[len(migrations)-1].version }

// rawExec runs statements on the database file outside Store, the way an
// older or newer program would have left it.
func rawExec(t *testing.T, path string, statements ...string) {
	t.Helper()
	database, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	for _, statement := range statements {
		if _, err := database.Exec(statement); err != nil {
			t.Fatalf("%s: %v", statement, err)
		}
	}
}

func openAndClose(t *testing.T, path string) {
	t.Helper()
	database, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
}

// TestPendingMigrationSnapshotsFirst: a database one migration behind is
// copied to <db>.pre-v<latest> before migrating; the copy opens and holds the
// old schema, and only the newest three snapshots are kept.
func TestPendingMigrationSnapshotsFirst(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hx-pxy.db")
	openAndClose(t, path)
	latest := latestVersion()
	// Roll the newest migration back (it adds client_ip_audits.country and .origin).
	rawExec(t, path,
		"ALTER TABLE client_ip_audits DROP COLUMN country",
		"ALTER TABLE client_ip_audits DROP COLUMN origin",
		fmt.Sprintf("DELETE FROM schema_migrations WHERE version = %d", latest),
		fmt.Sprintf("PRAGMA user_version = %d", latest-1),
		"INSERT INTO system_metadata(key, value, updated_at) VALUES ('kept', 'before-migration', 'now')",
	)
	for _, old := range []int{10, 20, 30} {
		if err := os.WriteFile(MigrationBackupPath(path, old), []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	database, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if version, _ := database.SchemaVersion(ctx); version != latest {
		t.Fatalf("schema version = %d, want %d", version, latest)
	}

	backup := MigrationBackupPath(path, latest)
	info, err := os.Stat(backup)
	if err != nil {
		t.Fatalf("no pre-migration snapshot: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("snapshot mode = %v, want 0600", info.Mode().Perm())
	}
	snapshot, err := sql.Open("sqlite", backup+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close()
	var recorded int
	if err := snapshot.QueryRow("SELECT MAX(version) FROM schema_migrations").Scan(&recorded); err != nil {
		t.Fatalf("snapshot does not open as a database: %v", err)
	}
	if recorded != latest-1 {
		t.Fatalf("snapshot schema = %d, want the pre-migration %d", recorded, latest-1)
	}
	var kept string
	if err := snapshot.QueryRow("SELECT value FROM system_metadata WHERE key = 'kept'").Scan(&kept); err != nil || kept != "before-migration" {
		t.Fatalf("snapshot data = %q, %v", kept, err)
	}

	for version, want := range map[int]bool{10: false, 20: true, 30: true, latest: true} {
		_, err := os.Stat(MigrationBackupPath(path, version))
		if exists := err == nil; exists != want {
			t.Fatalf("pre-v%d exists = %v, want %v", version, exists, want)
		}
	}
}

func TestUpToDateDatabaseTakesNoSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hx-pxy.db")
	openAndClose(t, path)
	openAndClose(t, path)
	if matches, _ := filepath.Glob(path + ".pre-v*"); len(matches) != 0 {
		t.Fatalf("snapshots without a pending migration: %v", matches)
	}
}

// TestNewerSchemaOpensInSafeMode: user_version = latest+1 (an older program
// after a downgrade) opens without migrating and reports schema_newer.
func TestNewerSchemaOpensInSafeMode(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hx-pxy.db")
	openAndClose(t, path)
	newer := latestVersion() + 1
	rawExec(t, path,
		fmt.Sprintf("PRAGMA user_version = %d", newer),
		"INSERT INTO system_metadata(key, value, updated_at) VALUES ('kept', 'from-newer', 'now')",
	)

	database, err := Open(ctx, path)
	if err != nil {
		t.Fatalf("Open() of a newer database = %v, want safe mode", err)
	}
	defer database.Close()
	state := database.SchemaState()
	if !state.Newer || state.Version != newer || state.Supported != latestVersion() {
		t.Fatalf("schema state = %+v", state)
	}
	if value, err := database.GetMetadata(ctx, "kept"); err != nil || value != "from-newer" {
		t.Fatalf("read in safe mode = %q, %v", value, err)
	}
	if matches, _ := filepath.Glob(path + ".pre-v*"); len(matches) != 0 {
		t.Fatalf("safe mode took snapshots: %v", matches)
	}
}
