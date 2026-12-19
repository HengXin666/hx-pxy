package main

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/adopt"
	"github.com/HengXin666/hx-pxy/internal/store"
)

func TestRunAdoptCommand(t *testing.T) {
	from, into := filepath.Join(t.TempDir(), "client"), filepath.Join(t.TempDir(), "server")
	source, err := store.Open(context.Background(), filepath.Join(from, adopt.DatabaseFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := source.SetMetadata(context.Background(), "client_settings", `{"mode":"rule"}`); err != nil {
		t.Fatal(err)
	}
	_ = source.Close()
	for _, env := range []string{"HX_PXY_DATABASE", "HX_PXY_MASTER_KEY", "HX_PXY_RUNTIME_CONFIG"} {
		t.Setenv(env, "")
	}
	var out bytes.Buffer
	if err := runAdopt([]string{"--from", from, "--data-dir", into, "--dry-run"}, &out, &out); err != nil {
		t.Fatalf("dry run: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "dry run") || !strings.Contains(out.String(), "settings     create") {
		t.Fatalf("output = %s", out.String())
	}
	out.Reset()
	if err := runAdopt([]string{"--from", from, "--data-dir", into, "--json"}, &out, &out); err != nil {
		t.Fatalf("import: %v", err)
	}
	var report adopt.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.DryRun || report.Settings != adopt.Create {
		t.Fatalf("json report %s: %v", out.String(), err)
	}
	if err := runAdopt([]string{"--from", from, "--data-dir", from}, &out, &out); err == nil {
		t.Fatal("adopting a directory into itself must fail")
	}
}
