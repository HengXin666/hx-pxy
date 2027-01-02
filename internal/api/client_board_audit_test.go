package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// The board filters by the audited exit country, purity band and grade, not by what the name says
func TestBoardNodesFiltersByAudit(t *testing.T) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(t.TempDir(), "client.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	at := time.Now().UTC()
	if err := database.PutClientIPAudits(ctx, []store.ClientIPAuditRecord{
		{Node: "🇭🇰 HK 01", ExitIP: "203.0.113.1", Type: "residential", Grade: "A", Country: "JP", Origin: "native", CheckedAt: at},
		{Node: "US 01", ExitIP: "203.0.113.2", Type: "datacenter", Grade: "D", Country: "US", Origin: "broadcast", CheckedAt: at},
	}); err != nil {
		t.Fatal(err)
	}
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	service, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(&boardDataplane{}),
		clientprofile.WithIPAuditStore(database))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithClient(service, testClientToken))
	if err != nil {
		t.Fatal(err)
	}
	handler := server.Handler()
	type page struct {
		Matched int
		Items   []struct{ Name, ExitCountry, Band string }
		Facets  struct{ ExitCountries, Bands, Grades []struct{ Key string } }
	}
	read := func(query string) page {
		got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/board/nodes?"+query, "", nil)
		if got.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", query, got.Code, got.Body)
		}
		var out page
		if err := json.Unmarshal(got.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if jp := read("exitCountry=JP"); jp.Matched != 1 || jp.Items[0].Name != "🇭🇰 HK 01" || jp.Items[0].Band != "native-residential" {
		t.Fatalf("exitCountry=JP %+v", jp)
	}
	if polluted := read("band=polluted&grade=D"); polluted.Matched != 1 || polluted.Items[0].ExitCountry != "US" {
		t.Fatalf("polluted %+v", polluted)
	}
	if unknown := read("band=unknown&exitCountry=-"); unknown.Matched != 1 || unknown.Items[0].Name != "🇯🇵 JP 01" {
		t.Fatalf("unknown %+v", unknown)
	}
	if all := read(""); len(all.Facets.ExitCountries) != 3 || len(all.Facets.Bands) != 3 || len(all.Facets.Grades) != 3 {
		t.Fatalf("facets %+v", all.Facets)
	}
}
