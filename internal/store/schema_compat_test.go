package store

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestMigrationsDeclareExpandOrContract is the lint for the expand/contract
// discipline: every migration after the grandfathered ones says which it is,
// and an expand migration never removes, renames or rebuilds anything, so the
// previous release keeps reading and writing its result.
func TestMigrationsDeclareExpandOrContract(t *testing.T) {
	for _, m := range migrations {
		for _, problem := range migrationKindProblems(m) {
			t.Errorf("migration %d (%s): %s", m.version, m.name, problem)
		}
	}
}

func TestMigrationKindLintRejectsUnsafeExpand(t *testing.T) {
	next := grandfatheredContractThrough + 1
	for name, m := range map[string]migration{
		"unlabelled":       {version: next, sql: "CREATE TABLE x (id TEXT) STRICT;"},
		"drop":             {version: next, kind: migrationExpand, sql: "DROP TABLE x;"},
		"rename":           {version: next, kind: migrationExpand, sql: "ALTER TABLE x RENAME TO y;"},
		"rebuild":          {version: next, kind: migrationExpand, disableForeignKeys: true, sql: "CREATE TABLE x (id TEXT) STRICT;"},
		"not null no dflt": {version: next, kind: migrationExpand, sql: "ALTER TABLE x ADD COLUMN y TEXT NOT NULL;"},
		"labelled old":     {version: grandfatheredContractThrough, kind: migrationExpand, sql: "CREATE TABLE x (id TEXT) STRICT;"},
	} {
		if len(migrationKindProblems(m)) == 0 {
			t.Errorf("%s: the lint accepted it", name)
		}
	}
	safe := migration{version: next, kind: migrationExpand, sql: "ALTER TABLE x ADD COLUMN y TEXT NOT NULL DEFAULT ''; CREATE INDEX i ON x(y);"}
	if problems := migrationKindProblems(safe); len(problems) != 0 {
		t.Errorf("a safe expand was rejected: %v", problems)
	}
}

var addNotNullColumn = regexp.MustCompile(`(?is)ADD\s+COLUMN[^;]*?NOT\s+NULL[^;,]*`)

func migrationKindProblems(m migration) []string {
	if m.version <= grandfatheredContractThrough {
		if m.kind != "" {
			return []string{"grandfathered as contract; do not label it"}
		}
		return nil
	}
	switch m.kind {
	case migrationContract:
		return nil
	case migrationExpand:
	default:
		return []string{"must declare kind expand or contract"}
	}
	var problems []string
	upper := strings.ToUpper(m.sql)
	for _, forbidden := range []string{"DROP ", "RENAME "} {
		if strings.Contains(upper, forbidden) {
			problems = append(problems, "expand contains "+strings.TrimSpace(forbidden)+"; mark it contract")
		}
	}
	if m.disableForeignKeys {
		problems = append(problems, "expand rebuilds a table (disables foreign keys); mark it contract")
	}
	for _, match := range addNotNullColumn.FindAllString(m.sql, -1) {
		if !strings.Contains(strings.ToUpper(match), "DEFAULT") {
			problems = append(problems, "expand adds a NOT NULL column without DEFAULT; older programs cannot insert")
		}
	}
	return problems
}

// withExtraMigration makes this program one migration newer; the returned
// function turns it back into the older program. Tests using it mutate the
// global list and must not be parallel.
func withExtraMigration(t *testing.T, extra migration) (restore func()) {
	t.Helper()
	saved := migrations
	migrations = append(append([]migration{}, saved...), extra)
	restored := false
	restore = func() {
		if !restored {
			migrations, restored = saved, true
		}
	}
	t.Cleanup(restore)
	return restore
}

func openState(t *testing.T, path string) (SchemaState, *Store) {
	t.Helper()
	database, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database.SchemaState(), database
}

// TestExpandMigrationKeepsOlderProgramWritable: a newer program adds an
// expand migration; the older program then opens the ahead database inside
// the window, writable, and leaves the recorded window alone.
func TestExpandMigrationKeepsOlderProgramWritable(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hx-pxy.db")
	older := latestVersion()
	restore := withExtraMigration(t, migration{
		version: older + 1, name: "expand_probe", kind: migrationExpand,
		sql: "CREATE TABLE expand_probe (id TEXT PRIMARY KEY) STRICT; ALTER TABLE port_forwards ADD COLUMN probe TEXT NOT NULL DEFAULT '';",
	})
	newer, database := openState(t, path)
	if newer.Version != older+1 || newer.CompatFrom != older || newer.Ahead || newer.Newer {
		t.Fatalf("newer program state = %+v", newer)
	}
	_ = database.Close()
	restore()

	state, database := openState(t, path)
	if !state.Ahead || state.Newer || state.CompatFrom != older || state.Version != older+1 {
		t.Fatalf("older program inside the window = %+v, want ahead and writable", state)
	}
	if err := database.SetMetadata(ctx, "written_by_older", "yes"); err != nil {
		t.Fatalf("older program cannot write: %v", err)
	}
	from, at, err := readCompat(ctx, database.db)
	if err != nil || from != older || at != older+1 {
		t.Fatalf("older program rewrote the window: from=%d at=%d err=%v", from, at, err)
	}
}

// TestContractMigrationMakesOlderProgramReadOnly: a contract migration closes
// the window for every program that does not know it.
func TestContractMigrationMakesOlderProgramReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hx-pxy.db")
	older := latestVersion()
	restore := withExtraMigration(t, migration{
		version: older + 1, name: "contract_probe", kind: migrationContract,
		sql: "ALTER TABLE port_forwards DROP COLUMN note;",
	})
	if state, database := openState(t, path); state.CompatFrom != older+1 {
		t.Fatalf("contract migration window = %+v", state)
	} else {
		_ = database.Close()
	}
	restore()

	state, _ := openState(t, path)
	if !state.Ahead || !state.Newer || state.CompatFrom != older+1 {
		t.Fatalf("older program outside the window = %+v, want read-only", state)
	}
}

// TestCompatWindowRecordedForExistingDatabase: a database a pre-#110 program
// left (no window recorded) gets one on open; both apply paths record it.
func TestCompatWindowRecordedForExistingDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hx-pxy.db")
	openAndClose(t, path)
	rawExec(t, path, "DELETE FROM system_metadata WHERE key IN ('schema_compat_from', 'schema_compat_version')")
	_, database := openState(t, path)
	from, at, err := readCompat(ctx, database.db)
	latest := latestVersion()
	if err != nil || from != compatFrom(latest) || at != latest {
		t.Fatalf("window = from %d at %d (%v), want %d at %d", from, at, err, compatFrom(latest), latest)
	}
	if compatFrom(latest) != grandfatheredContractThrough {
		t.Fatalf("compat_from(%d) = %d, want the grandfathered %d", latest, compatFrom(latest), grandfatheredContractThrough)
	}
}
