package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/portforward"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

type systemInfoBody struct {
	Version      string   `json:"version"`
	Features     []string `json:"features"`
	APILevel     int      `json:"api_level"`
	Capabilities []string `json:"capabilities"`
	SchemaNewer  bool     `json:"schema_newer"`
	Schema       *struct {
		Version    int  `json:"version"`
		Supported  int  `json:"supported"`
		CompatFrom *int `json:"compat_from"`
	} `json:"schema"`
}

func readSystemInfo(t *testing.T, options ...Option) systemInfoBody {
	t.Helper()
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)), options...)
	if err != nil {
		t.Fatal(err)
	}
	got := localRequest(t, server.Handler(), http.MethodGet, "/api/v1/system/info", "", "", nil)
	var body systemInfoBody
	if got.Code != http.StatusOK || json.Unmarshal(got.Body.Bytes(), &body) != nil {
		t.Fatalf("system/info = %d %s", got.Code, got.Body)
	}
	return body
}

// #111: a front end decides by api_level, capabilities and schema, not by a 404.
func TestSystemInfoAdvertisesLevelCapabilitiesAndSchema(t *testing.T) {
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "client.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	client, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(&clientDataplane{}))
	if err != nil {
		t.Fatal(err)
	}
	forwards, err := portforward.NewService(database, portforward.WithSSHCommand("false"))
	if err != nil {
		t.Fatal(err)
	}
	state := database.SchemaState()
	state.Version, _ = database.SchemaVersion(context.Background())
	body := readSystemInfo(t, WithClient(client, testClientToken), WithForwards(forwards, client),
		WithSystemInfo(SystemInfo{Application: "HX-Pxy", Version: "client-v0.3.16", Profile: "client",
			Schema: &SchemaInfo{Version: state.Version, Supported: state.Supported}}))
	if body.APILevel != apiLevel || apiLevel < 2 {
		t.Fatalf("api_level = %d", body.APILevel)
	}
	if !slices.Contains(body.Features, "forwards") || !slices.Contains(body.Features, "client") {
		t.Fatalf("features = %v, want client and forwards", body.Features)
	}
	want := []string{"client.delay-batch", "client.forwards", "client.restart-event", "handover"}
	if !slices.Equal(body.Capabilities, want) {
		t.Fatalf("capabilities = %v, want %v", body.Capabilities, want)
	}
	if body.Schema == nil || body.Schema.Version != state.Version || body.Schema.Supported != state.Supported ||
		body.Schema.Version == 0 || body.Schema.CompatFrom != nil {
		t.Fatalf("schema = %+v, want %+v without compat_from", body.Schema, state)
	}
}

func TestSystemInfoWithoutClientLayer(t *testing.T) {
	body := readSystemInfo(t, WithSystemInfo(SystemInfo{Application: "HX-Pxy", Version: "1.2.3"}))
	if !slices.Equal(body.Capabilities, []string{"client.restart-event"}) {
		t.Fatalf("capabilities = %v", body.Capabilities)
	}
	if slices.Contains(body.Features, "forwards") || body.Schema != nil {
		t.Fatalf("features = %v schema = %+v", body.Features, body.Schema)
	}
}
