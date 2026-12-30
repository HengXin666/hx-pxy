package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// Nodes sharing an exit keep a summary row without a report and read the
// exit's report back; a node with its own report keeps it
func TestClientIPExitBacksSummaryRows(t *testing.T) {
	ctx := context.Background()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "hx-pxy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	if _, err := database.GetClientIPExit(ctx, "203.0.113.10"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing exit = %v", err)
	}
	if err := database.PutClientIPExit(ctx, ClientIPExitRecord{ExitIP: "203.0.113.10", Report: `{"ip":"203.0.113.10"}`, CheckedAt: at}); err != nil {
		t.Fatal(err)
	}
	summaries := []ClientIPAuditRecord{
		{Node: "HK 01", ExitIP: "203.0.113.10", Type: "datacenter", Grade: "A", Score: 95, Tags: []string{"grade-a"}, CheckedAt: at},
		{Node: "HK 02", ExitIP: "203.0.113.10", Type: "datacenter", Grade: "A", Score: 95, Tags: []string{"grade-a"}, CheckedAt: at},
		{Node: "JP 01", ExitIP: "203.0.113.20", Type: "residential", Grade: "B", Report: `{"own":true}`, CheckedAt: at},
	}
	if err := database.PutClientIPAudits(ctx, summaries); err != nil {
		t.Fatal(err)
	}
	for node, want := range map[string]string{"HK 02": `{"ip":"203.0.113.10"}`, "JP 01": `{"own":true}`} {
		record, err := database.GetClientIPAudit(ctx, node)
		if err != nil || record.Report != want {
			t.Fatalf("%s = %+v, %v", node, record, err)
		}
	}
	exit, err := database.GetClientIPExit(ctx, "203.0.113.10")
	if err != nil || !exit.CheckedAt.Equal(at) {
		t.Fatalf("exit = %+v, %v", exit, err)
	}
	if list, _ := database.ListClientIPAudits(ctx); len(list) != 3 {
		t.Fatalf("list = %+v", list)
	}
}
