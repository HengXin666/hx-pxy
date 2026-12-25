package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/instance"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// behindDatabase is a database one migration behind this program, the way the
// previous release left it, with a marker row.
func behindDatabase(t *testing.T, keepNewestTable bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hx-pxy.db")
	database, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	_ = database.Close()
	latest := store.LatestSchemaVersion()
	statements := []string{
		fmt.Sprintf("DELETE FROM schema_migrations WHERE version = %d", latest),
		fmt.Sprintf("PRAGMA user_version = %d", latest-1),
		"INSERT INTO system_metadata(key, value, updated_at) VALUES ('kept', 'previous-release', 'now')",
	}
	if !keepNewestTable {
		statements = append([]string{"DROP TABLE port_forwards"}, statements...)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	for _, statement := range statements {
		if _, err := raw.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func fileDigest(t *testing.T, path string) [32]byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return sha256.Sum256(content)
}

func directoryNames(t *testing.T, directory string) []string {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

func TestMigrateCheckMigratesACopyOnly(t *testing.T) {
	path := behindDatabase(t, false)
	before, names := fileDigest(t, path), directoryNames(t, filepath.Dir(path))
	var out, errOut bytes.Buffer
	if err := runMigrate([]string{"--check", "--database", path}, &out, &errOut); err != nil {
		t.Fatalf("check of a healthy database failed: %v\n%s", err, errOut.String())
	}
	var result store.MigrationCheck
	if err := json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("output %q: %v", out.String(), err)
	}
	latest := store.LatestSchemaVersion()
	if result.From.Version != latest-1 || result.To.Version != latest || result.Integrity != "ok" {
		t.Fatalf("check = %+v", result)
	}
	if fileDigest(t, path) != before {
		t.Fatal("the check changed the live database")
	}
	if after := directoryNames(t, filepath.Dir(path)); strings.Join(after, ",") != strings.Join(names, ",") {
		t.Fatalf("the check left files behind: %v -> %v", names, after)
	}
}

func TestMigrateCheckFailsWithoutTouchingTheDatabase(t *testing.T) {
	// The newest migration's table is still there, so re-running it fails.
	failing := behindDatabase(t, true)
	corrupt := filepath.Join(t.TempDir(), "hx-pxy.db")
	if err := os.WriteFile(corrupt, bytes.Repeat([]byte("not a database "), 512), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"failing migration": failing, "corrupt file": corrupt} {
		before := fileDigest(t, path)
		var out bytes.Buffer
		if err := runMigrate([]string{"--check", "--database", path}, &out, &out); err == nil {
			t.Errorf("%s: check passed: %s", name, out.String())
		}
		if fileDigest(t, path) != before {
			t.Errorf("%s: the failed check changed the live database", name)
		}
		if matches, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".*migrate-check*")); len(matches) != 0 {
			t.Errorf("%s: scratch copy left behind: %v", name, matches)
		}
	}
}

func TestMigrateCheckAndStatusWithoutDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hx-pxy.db")
	var out bytes.Buffer
	if err := runMigrate([]string{"--check", "--database", path}, &out, &out); err != nil || !strings.Contains(out.String(), `"missing":true`) {
		t.Fatalf("check without a database = %v %s", err, out.String())
	}
	out.Reset()
	if err := runMigrate([]string{"--status", "--database", path}, &out, &out); err != nil || !strings.Contains(out.String(), `"exists":false`) {
		t.Fatalf("status without a database = %v %s", err, out.String())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("status or check created the database")
	}
}

func TestMigrateStatusReportsWindow(t *testing.T) {
	path := behindDatabase(t, false)
	var out bytes.Buffer
	if err := runMigrate([]string{"--status", "--database", path}, &out, &out); err != nil {
		t.Fatal(err)
	}
	latest := store.LatestSchemaVersion()
	want := fmt.Sprintf(`"version":%d,"supported":%d,"compat_from":%d,`, latest-1, latest, latest-1)
	if !strings.Contains(out.String(), want) || !strings.Contains(out.String(), `"exists":true`) {
		t.Fatalf("status = %s, want %s", out.String(), want)
	}
}

func TestMigrateRestoreSnapshot(t *testing.T) {
	ctx := context.Background()
	path := behindDatabase(t, false)
	database, err := store.Open(ctx, path) // the new release migrates, snapshotting first
	if err != nil {
		t.Fatal(err)
	}
	_ = database.SetMetadata(ctx, "kept", "written-after-upgrade")
	_ = database.Close()
	latest := store.LatestSchemaVersion()

	lock, err := instance.Acquire(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runMigrate([]string{"--restore-snapshot", "--database", path}, &out, &out); err == nil {
		t.Fatal("restore replaced the database under a running control plane")
	}
	_ = lock.Close()

	out.Reset()
	if err := runMigrate([]string{"--restore-snapshot", "--database", path}, &out, &out); err != nil {
		t.Fatalf("restore: %v\n%s", err, out.String())
	}
	state, err := store.InspectSchema(ctx, path)
	if err != nil || state.Version != latest-1 {
		t.Fatalf("restored schema = %+v, %v", state, err)
	}
	if _, err := os.Stat(store.MigrationBackupPath(path, latest)); !os.IsNotExist(err) {
		t.Fatal("the snapshot is still there after being restored")
	}
	failed, _ := filepath.Glob(path + ".failed-*")
	if len(failed) == 0 {
		t.Fatal("the replaced database was not kept")
	}
	reopened, err := store.Open(ctx, failed[0])
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if value, _ := reopened.GetMetadata(ctx, "kept"); value != "written-after-upgrade" {
		t.Fatalf("kept failed database has %q", value)
	}
}

// TestMigrateCheckBesideOpenDatabase: the installer runs the check while the
// old control plane still has the database open (a live WAL).
func TestMigrateCheckBesideOpenDatabase(t *testing.T) {
	path := behindDatabase(t, false)
	live, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	if _, err := live.Exec("PRAGMA wal_autocheckpoint = 0; INSERT INTO system_metadata(key, value, updated_at) VALUES ('in-wal', 'x', 'now')"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + "-wal"); err != nil {
		t.Fatalf("no live WAL: %v", err)
	}
	var out bytes.Buffer
	if err := runMigrate([]string{"--check", "--database", path}, &out, &out); err != nil {
		t.Fatalf("check beside an open database: %v\n%s", err, out.String())
	}
	if _, err := live.Exec("INSERT INTO system_metadata(key, value, updated_at) VALUES ('after-check', 'x', 'now')"); err != nil {
		t.Fatalf("the open database is no longer writable: %v", err)
	}
}
