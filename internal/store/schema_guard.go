package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// migrationBackupsKept is how many pre-migration snapshots stay on disk.
const migrationBackupsKept = 3

// SchemaState is how the opened database relates to this program.
type SchemaState struct {
	// Version is the database's schema version (the larger of the recorded
	// migrations and PRAGMA user_version).
	Version int `json:"version"`
	// Supported is the newest version this program knows.
	Supported int `json:"supported"`
	// CompatFrom is the oldest schema a program must know to read and write
	// this database: the newest contract migration at or below Version
	// (schema_compat.go). 0 when an ahead database does not record it.
	CompatFrom int `json:"compat_from"`
	// Ahead is true when Version > Supported: the store opened without
	// migrating.
	Ahead bool `json:"ahead"`
	// Newer is true when this program is outside the database's
	// compatibility window (Ahead and Supported < CompatFrom, or the window
	// is not recorded for Version): the daemon runs in read-only safe mode.
	Newer bool `json:"newer"`
}

// SchemaState reports the schema check made when the store opened.
func (s *Store) SchemaState() SchemaState { return s.schema }

// SchemaNewer is SchemaState().Newer.
func (s *Store) SchemaNewer() bool { return s.schema.Newer }

// MigrationBackupPath is the snapshot taken before migrating to version.
func MigrationBackupPath(databasePath string, version int) string {
	return databasePath + ".pre-v" + strconv.Itoa(version)
}

/*
迁移前快照与库比程序新时的只读安全模式 (#51 R8)
.agents/notes/implemented/bug-fix/2026-12-20-schema-backup-and-newer-safe-mode.md
*/
func (s *Store) checkSchema(ctx context.Context, recorded int) (pending bool, err error) {
	var userVersion int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&userVersion); err != nil {
		return false, fmt.Errorf("read sqlite user_version: %w", err)
	}
	latest := migrations[len(migrations)-1].version
	version := max(recorded, userVersion)
	var storedFrom, storedAt int
	if version > latest {
		if storedFrom, storedAt, err = readCompat(ctx, s.db); err != nil {
			return false, err
		}
	}
	s.schema = evaluateSchema(version, storedFrom, storedAt)
	if s.schema.Ahead {
		return false, nil
	}
	if recorded >= latest {
		return false, nil
	}
	// A database with no migration yet is new and empty: nothing to keep.
	if recorded > 0 {
		if err := s.snapshotBeforeMigration(ctx, latest); err != nil {
			return false, err
		}
	}
	return true, nil
}

// snapshotBeforeMigration writes a consistent copy of the database with
// VACUUM INTO before the first pending migration runs, then keeps only the
// newest migrationBackupsKept snapshots. An existing snapshot for the same
// target (an earlier run that failed midway) is the older copy and is kept.
func (s *Store) snapshotBeforeMigration(ctx context.Context, target int) error {
	destination := MigrationBackupPath(s.path, target)
	if _, err := os.Lstat(destination); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("inspect migration backup: %w", err)
	}
	temporary := destination + ".tmp"
	_ = os.Remove(temporary)
	if _, err := s.db.ExecContext(ctx, "VACUUM INTO ?", temporary); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("snapshot database before migration to %d: %w", target, err)
	}
	if err := os.Chmod(temporary, 0o600); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("secure migration backup: %w", err)
	}
	if err := os.Rename(temporary, destination); err != nil {
		_ = os.Remove(temporary)
		return fmt.Errorf("publish migration backup: %w", err)
	}
	return pruneMigrationBackups(s.path, migrationBackupsKept)
}

func pruneMigrationBackups(databasePath string, keep int) error {
	matches, err := filepath.Glob(databasePath + ".pre-v*")
	if err != nil {
		return err
	}
	type snapshot struct {
		path    string
		version int
	}
	var snapshots []snapshot
	for _, match := range matches {
		version, err := strconv.Atoi(strings.TrimPrefix(match, databasePath+".pre-v"))
		if err != nil {
			continue // .tmp leftovers and foreign names are not ours to judge
		}
		snapshots = append(snapshots, snapshot{path: match, version: version})
	}
	sort.Slice(snapshots, func(i, j int) bool { return snapshots[i].version > snapshots[j].version })
	for index := keep; index < len(snapshots); index++ {
		if err := os.Remove(snapshots[index].path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove old migration backup: %w", err)
		}
	}
	return nil
}
