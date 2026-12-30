package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// boardDataplane answers a profile of three nodes in two groups.
type boardDataplane struct{ clientDataplane }

func (boardDataplane) ClientGroups(context.Context) ([]clientprofile.Group, error) {
	hk := clientprofile.GroupMember{Name: "🇭🇰 HK 01", Type: "vless", Alive: true, Delay: 90, Tested: 1798600000}
	return []clientprofile.Group{
		{Name: "节点选择", Type: "select", Now: "🇭🇰 HK 01", All: []clientprofile.GroupMember{
			hk, {Name: "🇯🇵 JP 01", Type: "trojan", Alive: false}, {Name: "DIRECT", Type: "direct", Alive: true}}},
		{Name: "美国", Type: "url-test", All: []clientprofile.GroupMember{hk, {Name: "US 01", Type: "ss", Alive: true}}},
	}, nil
}

func newBoardTestServer(t *testing.T) http.Handler {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "client.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	service, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(&boardDataplane{}))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithClient(service, testClientToken))
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler()
}

func boardPage(t *testing.T, handler http.Handler, query string) (page struct {
	Total, Matched int
	Items          []struct {
		Name, Region, State string
		GroupCount          int
		TestedAt            *string
		Tags                []string
	}
	Facets struct{ Regions []struct{ Key string } }
}) {
	t.Helper()
	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/board/nodes?"+query, "", nil)
	if got.Code != http.StatusOK {
		t.Fatalf("board %s: %d %s", query, got.Code, got.Body)
	}
	if err := json.Unmarshal(got.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	return page
}

func TestBoardNodesFiltersAndPagesTheLeaves(t *testing.T) {
	handler := newBoardTestServer(t)
	all := boardPage(t, handler, "")
	if all.Total != 3 || all.Matched != 3 || all.Items[0].Name != "🇭🇰 HK 01" || all.Items[0].GroupCount != 2 || all.Items[0].TestedAt == nil {
		t.Fatalf("whole board %+v", all)
	}
	if dead := boardPage(t, handler, "state=dead"); dead.Matched != 1 || dead.Items[0].Name != "🇯🇵 JP 01" {
		t.Fatalf("dead %+v", dead)
	}
	if us := boardPage(t, handler, "group="+url.QueryEscape("美国")+"&limit=1&offset=1"); us.Matched != 2 || len(us.Items) != 1 || us.Items[0].Name != "US 01" {
		t.Fatalf("group page %+v", us)
	}
	names := clientRequest(t, handler, http.MethodGet, "/api/v1/client/board/nodes?names=1&region=JP", "", nil)
	if !strings.Contains(names.Body.String(), `"names":["🇯🇵 JP 01"]`) {
		t.Fatalf("names: %s", names.Body)
	}
	if bad := clientRequest(t, handler, http.MethodGet, "/api/v1/client/board/nodes?window=2d", "", nil); bad.Code != http.StatusBadRequest {
		t.Fatalf("bad window %d", bad.Code)
	}
}

func TestBoardBatchTagsAFilteredSet(t *testing.T) {
	handler := newBoardTestServer(t)
	created := clientRequest(t, handler, http.MethodPost, "/api/v1/client/profiles",
		`{"name":"a","type":"local","content":"proxies: []\nproxy-groups: []\nrules: []\n"}`, map[string]string{"If-Match": "0"})
	if created.Code != http.StatusOK && created.Code != http.StatusCreated {
		t.Fatalf("create profile: %d %s", created.Code, created.Body)
	}
	var profile struct{ ID string }
	_ = json.Unmarshal(created.Body.Bytes(), &profile)
	revision := func() string {
		var status struct{ Revision uint64 }
		_ = json.Unmarshal(clientRequest(t, handler, http.MethodGet, "/api/v1/client/status", "", nil).Body.Bytes(), &status)
		return strconv.FormatUint(status.Revision, 10)
	}
	if got := clientRequest(t, handler, http.MethodPut, "/api/v1/client/profiles/active", `{"id":"`+profile.ID+`"}`,
		map[string]string{"If-Match": revision()}); got.Code != http.StatusOK {
		t.Fatalf("activate: %d %s", got.Code, got.Body)
	}
	tagged := clientRequest(t, handler, http.MethodPost, "/api/v1/client/board/batch",
		`{"action":"tag","tag":"备用","filter":{"group":"美国"}}`, map[string]string{"If-Match": revision()})
	if tagged.Code != http.StatusOK || !strings.Contains(tagged.Body.String(), `"changed":2`) {
		t.Fatalf("tag: %d %s", tagged.Code, tagged.Body)
	}
	if page := boardPage(t, handler, "tag="+url.QueryEscape("备用")); page.Matched != 2 {
		t.Fatalf("tagged nodes %+v", page)
	}
	both := clientRequest(t, handler, http.MethodPost, "/api/v1/client/board/batch",
		`{"action":"tag","tag":"x","names":["US 01"],"filter":{}}`, map[string]string{"If-Match": revision()})
	if both.Code != http.StatusBadRequest {
		t.Fatalf("names and filter: %d", both.Code)
	}
	unknown := clientRequest(t, handler, http.MethodPost, "/api/v1/client/board/batch",
		`{"action":"explode","names":["US 01"]}`, map[string]string{"If-Match": revision()})
	if unknown.Code != http.StatusBadRequest {
		t.Fatalf("unknown action: %d %s", unknown.Code, unknown.Body)
	}
}

func TestBoardGroupsCarriesHealthAndSubscription(t *testing.T) {
	handler := newBoardTestServer(t)
	got := clientRequest(t, handler, http.MethodGet, "/api/v1/client/board/groups?window=15m", "", nil)
	if got.Code != http.StatusOK {
		t.Fatalf("groups: %d %s", got.Code, got.Body)
	}
	for _, field := range []string{`"window":"15m"`, `"subscription":null`, `"name":"美国"`, `"health":{"size":2`, `"recent":[]`} {
		if !strings.Contains(got.Body.String(), field) {
			t.Fatalf("groups lacks %s: %s", field, got.Body)
		}
	}
}
