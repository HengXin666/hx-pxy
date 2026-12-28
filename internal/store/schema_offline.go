package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// The offline schema tools behind `hx-pxyd migrate`: the installer runs them
// as root next to (or instead of) the control plane, so none of them migrates
// or writes the live database; only RestoreMigrationBackup replaces it, and
// only while the control plane is stopped.

// LatestSchemaVersion is the newest schema this program knows.
func LatestSchemaVersion() int { return migrations[len(migrations)-1].version }

// MigrationCheck is the result of CheckMigration.
type MigrationCheck struct {
	// Missing: there is no database yet, so there is nothing to migrate.
	Missing bool `json:"missing"`
	// From is the live database as this program sees it before migrating.
	From SchemaState `json:"from"`
	// To is the migrated copy.
	To SchemaState `json:"to"`
	// Integrity is PRAGMA quick_check of the migrated copy ("ok").
	Integrity string `json:"integrity"`
}

func openReadOnly(path string) (*sql.DB, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(absolute); err != nil {
		return nil, err
	}
	dsn := "file:" + (&url.URL{Path: absolute}).EscapedPath() + "?mode=ro&_pragma=busy_timeout(5000)"
	// Without a WAL file no connection has the database open and every
	// committed page is in the main file: read it immutable, so SQLite creates
	// no -wal/-shm next to it (which a read-only connection could not remove,
	// and which root would own).
	if _, err := os.Stat(absolute + "-wal"); errors.Is(err, os.ErrNotExist) {
		dsn += "&immutable=1"
	}
	database, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open %s read-only: %w", path, err)
	}
	database.SetMaxOpenConns(1)
	return database, nil
}

// InspectSchema reports how the database at path relates to this program
// without migrating it or writing anything.
func InspectSchema(ctx context.Context, path string) (SchemaState, error) {
	database, err := openReadOnly(path)
	if err != nil {
		return SchemaState{}, err
	}
	defer database.Close()
	return inspect(ctx, database)
}

func inspect(ctx context.Context, database *sql.DB) (SchemaState, error) {
	recorded := 0
	if tableExists(ctx, database, "schema_migrations") {
		if err := database.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&recorded); err != nil {
			return SchemaState{}, fmt.Errorf("read schema version: %w", err)
		}
	}
	var userVersion int
	if err := database.QueryRowContext(ctx, "PRAGMA user_version").Scan(&userVersion); err != nil {
		return SchemaState{}, fmt.Errorf("read sqlite user_version: %w", err)
	}
	version := max(recorded, userVersion)
	var storedFrom, storedAt int
	if version > migrations[len(migrations)-1].version {
		var err error
		if storedFrom, storedAt, err = readCompat(ctx, database); err != nil {
			return SchemaState{}, err
		}
	}
	return evaluateSchema(version, storedFrom, storedAt), nil
}

// CheckMigration is the offline migration pre-check: VACUUM INTO a scratch
// copy next to the database, open the copy the way the daemon would (running
// every pending migration), quick_check it, and delete it. The live database
// is only read. A copy this program would serve read-only (outside the
// compatibility window) fails the check too.
func CheckMigration(ctx context.Context, path string) (MigrationCheck, error) {
	source, err := openReadOnly(path)
	if errors.Is(err, os.ErrNotExist) {
		return MigrationCheck{Missing: true}, nil
	}
	if err != nil {
		return MigrationCheck{}, err
	}
	defer source.Close()
	var check MigrationCheck
	if check.From, err = inspect(ctx, source); err != nil {
		return check, err
	}
	copyPath := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".migrate-check-"+strconv.Itoa(os.Getpid()))
	removeScratch(copyPath)
	defer removeScratch(copyPath)
	if _, err := source.ExecContext(ctx, "VACUUM INTO ?", copyPath); err != nil {
		return check, fmt.Errorf("copy database for the migration check: %w", err)
	}
	_ = source.Close()
	migrated, err := Open(ctx, copyPath)
	if err != nil {
		return check, fmt.Errorf("migrate the copy: %w", err)
	}
	defer migrated.Close()
	check.To = migrated.SchemaState()
	status, err := migrated.Status(ctx)
	if err != nil {
		return check, err
	}
	check.Integrity = status.Integrity
	if status.Integrity != "ok" {
		return check, fmt.Errorf("migrated copy failed quick_check: %s", status.Integrity)
	}
	if check.To.Newer {
		return check, fmt.Errorf("database schema %d is outside this program's window (compat_from %d, supports %d): it would serve it read-only",
			check.To.Version, check.To.CompatFrom, check.To.Supported)
	}
	return check, nil
}

// removeScratch deletes the check copy with its WAL, SHM and the snapshot
// Open takes of it before migrating.
func removeScratch(copyPath string) {
	matches, _ := filepath.Glob(copyPath + "*")
	for _, match := range matches {
		_ = os.Remove(match)
	}
}

// RestoreMigrationBackup puts the snapshot taken before migrating to version
// (MigrationBackupPath) back in place of the database. The database it
// replaces, with its WAL and SHM, is kept as <db>.failed-<UTC timestamp>,
// returned as failedPath. The control plane must be stopped.
func RestoreMigrationBackup(ctx context.Context, path string, version int, now time.Time) (restored SchemaState, failedPath string, err error) {
	snapshot := MigrationBackupPath(path, version)
	backup, err := openReadOnly(snapshot)
	if err != nil {
		return SchemaState{}, "", fmt.Errorf("migration backup %s: %w", snapshot, err)
	}
	var integrity string
	if err := backup.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&integrity); err != nil || integrity != "ok" {
		_ = backup.Close()
		return SchemaState{}, "", fmt.Errorf("migration backup %s failed quick_check: %q %v", snapshot, integrity, err)
	}
	restored, err = inspect(ctx, backup)
	_ = backup.Close()
	if err != nil {
		return SchemaState{}, "", err
	}
	failedPath = path + ".failed-" + now.UTC().Format("20060102T150405Z")
	var moved []string
	undo := func() {
		for _, suffix := range moved {
			_ = os.Rename(failedPath+suffix, path+suffix)
		}
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Rename(path+suffix, failedPath+suffix); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			undo()
			return SchemaState{}, "", fmt.Errorf("set the failed database%s aside: %w", suffix, err)
		}
		moved = append(moved, suffix)
	}
	if err := os.Rename(snapshot, path); err != nil {
		undo()
		return SchemaState{}, "", fmt.Errorf("put the migration backup in place: %w", err)
	}
	return restored, failedPath, nil
}
