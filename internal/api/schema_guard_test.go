package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// newerDatabase is a store whose file a newer hx-pxy wrote: user_version is
// one past what this program knows.
func newerDatabase(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "hx-pxy.db")
	database, err := store.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	supported := database.SchemaState().Supported
	_ = database.Close()
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version = " + strconv.Itoa(supported+1)); err != nil {
		t.Fatal(err)
	}
	_ = raw.Close()
	database, err = store.Open(context.Background(), path)
	if err != nil {
		t.Fatalf("a newer database must open in safe mode: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func TestSchemaNewerServesReadsAndRefusesWrites(t *testing.T) {
	database := newerDatabase(t)
	if !database.SchemaNewer() {
		t.Fatal("store did not flag schema_newer")
	}
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	client, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(&clientDataplane{}))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithClient(client, testClientToken),
		WithSystemInfo(SystemInfo{Application: "HX-Pxy", Version: "test", Profile: "client", SchemaNewer: database.SchemaNewer()}))
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()

	status := clientRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", nil)
	var body struct {
		SchemaNewer bool   `json:"schemaNewer"`
		Mode        string `json:"mode"`
	}
	if status.Code != http.StatusOK || json.Unmarshal(status.Body.Bytes(), &body) != nil || !body.SchemaNewer || body.Mode == "" {
		t.Fatalf("status = %d %s, want 200 with schemaNewer", status.Code, status.Body)
	}
	info := clientRequest(t, handler, http.MethodGet, "/api/v1/system/info", "", nil)
	var system struct {
		SchemaNewer bool `json:"schema_newer"`
	}
	if info.Code != http.StatusOK || json.Unmarshal(info.Body.Bytes(), &system) != nil || !system.SchemaNewer {
		t.Fatalf("system info = %d %s, want schema_newer", info.Code, info.Body)
	}
	write := clientRequest(t, handler, http.MethodPut, "/api/v1/client/mode", `{"mode":"global"}`, nil)
	if write.Code != http.StatusServiceUnavailable || clientErrorCode(t, write) != "schema_newer" {
		t.Fatalf("write = %d %s, want 503 schema_newer", write.Code, write.Body)
	}
	if settings, _ := client.Settings(context.Background()); settings.Mode == clientprofile.ModeGlobal {
		t.Fatal("the refused write changed the mode")
	}
}

func TestCurrentSchemaKeepsWritesOpen(t *testing.T) {
	server, _ := newClientTestServer(t)
	write := clientRequest(t, server.Handler(), http.MethodPut, "/api/v1/client/mode", `{"mode":"global"}`, nil)
	if write.Code != http.StatusOK && write.Code != http.StatusNoContent {
		t.Fatalf("write = %d %s", write.Code, write.Body)
	}
}
