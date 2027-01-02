package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The summary row keeps country and origin; migration 50 fills them for rows written before it, from the
// row's own report or its exit's, and leaves rows without a readable report empty
func TestClientIPAuditCountryOrigin(t *testing.T) {
	ctx := context.Background()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "hx-pxy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	at := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	if err := database.PutClientIPAudit(ctx, ClientIPAuditRecord{Node: "new", ExitIP: "203.0.113.1", Type: "residential",
		Grade: "A", Country: "JP", Origin: "native", CheckedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := database.PutClientIPExit(ctx, ClientIPExitRecord{ExitIP: "203.0.113.10",
		Report: `{"ip":"203.0.113.10","country":"hk","type":{"origin":"broadcast"}}`, CheckedAt: at}); err != nil {
		t.Fatal(err)
	}
	old := []ClientIPAuditRecord{
		{Node: "shared", ExitIP: "203.0.113.10", Type: "datacenter", Grade: "B", CheckedAt: at},
		{Node: "own", ExitIP: "203.0.113.20", Type: "residential", Grade: "A",
			Report: `{"country":"US","type":{"origin":"native"}}`, CheckedAt: at},
		{Node: "none", ExitIP: "203.0.113.30", Type: "unknown", Grade: "unknown", CheckedAt: at},
	}
	if err := database.PutClientIPAudits(ctx, old); err != nil {
		t.Fatal(err)
	}
	sql := migrationSQL(t, 50)
	if _, err := database.db.ExecContext(ctx, sql[strings.Index(sql, "UPDATE"):]); err != nil {
		t.Fatal(err)
	}
	list, err := database.ListClientIPAudits(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][2]string{"new": {"JP", "native"}, "shared": {"HK", "broadcast"}, "own": {"US", "native"}, "none": {"", ""}}
	for _, record := range list {
		if got := [2]string{record.Country, record.Origin}; got != want[record.Node] {
			t.Errorf("%s = %v, want %v", record.Node, got, want[record.Node])
		}
	}
	one, err := database.GetClientIPAudit(ctx, "shared")
	if err != nil || one.Country != "HK" || one.Origin != "broadcast" {
		t.Fatalf("get shared = %+v, %v", one, err)
	}
}

func migrationSQL(t *testing.T, version int) string {
	t.Helper()
	for _, m := range migrations {
		if m.version == version {
			return m.sql
		}
	}
	t.Fatalf("no migration %d", version)
	return ""
}
