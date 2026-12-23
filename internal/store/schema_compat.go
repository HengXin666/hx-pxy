package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// migrationKind says whether an older program can keep using the schema a
// migration produces.
//
//   - expand only adds (a table, a nullable or defaulted column, an index):
//     the previous release reads and writes the result unchanged.
//   - contract removes, renames or rebuilds something; it may only drop what
//     the previous release no longer reads, and it closes the window for every
//     program older than itself.
type migrationKind string

const (
	migrationExpand   migrationKind = "expand"
	migrationContract migrationKind = "contract"
)

// grandfatheredContractThrough: migrations up to this version predate the
// expand/contract discipline and all count as contract. Their SQL is frozen.
const grandfatheredContractThrough = 46

// The compatibility window is stored with the version it was computed for, so
// a database moved ahead by a program that does not record it (or a raw
// user_version bump) reads as "window unknown" rather than a stale window.
const (
	metadataCompatFrom    = "schema_compat_from"
	metadataCompatVersion = "schema_compat_version"
)

func (m migration) effectiveKind() migrationKind {
	if m.version > grandfatheredContractThrough && m.kind == migrationExpand {
		return migrationExpand
	}
	return migrationContract
}

// compatFrom is the newest contract migration at or below version: the
// oldest program version that can still read and write that schema.
func compatFrom(version int) int {
	from := 0
	for _, m := range migrations {
		if m.version <= version && m.effectiveKind() == migrationContract {
			from = m.version
		}
	}
	return from
}

// evaluateSchema relates a database at version to this program. storedFrom
// and storedAt are the recorded window, only consulted for an ahead database
// whose migrations this program does not know.
/*
迁移 expand/contract 与 compat_from, 兼容窗口内的旧程序照常读写 (#110)
.agents/notes/implemented/feature/2026-12-23-server-upgrade-rollback.md
*/
func evaluateSchema(version, storedFrom, storedAt int) SchemaState {
	latest := migrations[len(migrations)-1].version
	state := SchemaState{Version: version, Supported: latest}
	if version <= latest {
		state.CompatFrom = compatFrom(version)
		return state
	}
	state.Ahead = true
	state.CompatFrom = storedFrom
	state.Newer = storedAt != version || storedFrom <= 0 || storedFrom > latest
	return state
}

type queryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// readCompat returns the recorded window; missing keys (or no metadata table
// yet) read as 0.
func readCompat(ctx context.Context, database queryer) (from, at int, err error) {
	read := func(key string) (int, error) {
		var value string
		err := database.QueryRowContext(ctx, "SELECT value FROM system_metadata WHERE key = ?", key).Scan(&value)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, nil
		}
		if err != nil {
			return 0, fmt.Errorf("read %s: %w", key, err)
		}
		number, err := strconv.Atoi(value)
		if err != nil {
			return 0, nil // an unparsable window is an unknown window
		}
		return number, nil
	}
	if !tableExists(ctx, database, "system_metadata") {
		return 0, 0, nil
	}
	if from, err = read(metadataCompatFrom); err != nil {
		return 0, 0, err
	}
	if at, err = read(metadataCompatVersion); err != nil {
		return 0, 0, err
	}
	return from, at, nil
}

func tableExists(ctx context.Context, database queryer, name string) bool {
	var found int
	err := database.QueryRowContext(ctx, "SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?", name).Scan(&found)
	return err == nil
}

// writeCompat records the window of version; it runs inside each migration's
// transaction (recordMigration) and on open (settleCompat).
func writeCompat(ctx context.Context, database execer, version int) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for key, value := range map[string]int{metadataCompatFrom: compatFrom(version), metadataCompatVersion: version} {
		if _, err := database.ExecContext(ctx, `
INSERT INTO system_metadata(key, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at
`, key, strconv.Itoa(value), now); err != nil {
			return fmt.Errorf("record schema compatibility window: %w", err)
		}
	}
	return nil
}

// settleCompat runs after migrating. An ahead database keeps the window its
// newer program wrote; otherwise the state moves to the migrated version and
// a window missing or stale (a database a pre-#110 program left) is written.
func (s *Store) settleCompat(ctx context.Context, migrated bool) error {
	if s.schema.Ahead {
		return nil
	}
	if migrated {
		s.schema = evaluateSchema(s.schema.Supported, 0, 0)
	}
	from, at, err := readCompat(ctx, s.db)
	if err != nil {
		return err
	}
	if from == s.schema.CompatFrom && at == s.schema.Version {
		return nil
	}
	return writeCompat(ctx, s.db, s.schema.Version)
}
