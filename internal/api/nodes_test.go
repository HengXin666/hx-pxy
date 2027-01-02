package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/artifact"
	"github.com/HengXin666/hx-pxy/internal/bundle"
	"github.com/HengXin666/hx-pxy/internal/node"
)

type fakeNodeService struct {
	items    []node.Node
	settings node.QualitySettings
	// lastFilter records the projection the API asked for, so tests can assert
	// that view=summary actually reaches the service instead of being parsed
	// and dropped on the floor.
	lastFilter node.Filter
}

func (service *fakeNodeService) QualitySettings(context.Context) (node.QualitySettings, error) {
	if reflect.DeepEqual(service.settings, node.QualitySettings{}) {
		return node.DefaultQualitySettings(), nil
	}
	return service.settings, nil
}

func (service *fakeNodeService) UpdateQualitySettings(_ context.Context, settings node.QualitySettings) (node.QualitySettings, error) {
	service.settings = settings
	return settings, nil
}

func newNodeTestServer(t *testing.T, items []node.Node) *Server {
	t.Helper()
	server, err := NewServer(
		&stubBundleService{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithNodes(&fakeNodeService{items: items}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return server
}

func (service *fakeNodeService) List(_ context.Context, filter node.Filter) ([]node.Node, error) {
	service.lastFilter = filter
	items := make([]node.Node, 0, len(service.items))
	for _, item := range service.items {
		if filter.Protocol != "" && item.Protocol != filter.Protocol {
			continue
		}
		if filter.State != "" && item.LifecycleState != filter.State {
			continue
		}
		items = append(items, item)
	}
	return items, nil
}

func (service *fakeNodeService) Count(_ context.Context, filter node.Filter) (int, error) {
	items, err := service.List(context.Background(), filter)
	if err != nil {
		return 0, err
	}
	return len(items), nil
}

func (service *fakeNodeService) CountBySource(context.Context) ([]node.SourceCount, error) {
	counts := map[string]*node.SourceCount{}
	out := []node.SourceCount{}
	for _, item := range service.items {
		for _, source := range item.Sources {
			if counts[source.SubscriptionID] == nil {
				out = append(out, node.SourceCount{SourceID: source.SubscriptionID, States: map[string]int{}})
				counts[source.SubscriptionID] = &out[len(out)-1]
			}
			counts[source.SubscriptionID].Total++
			counts[source.SubscriptionID].States[item.LifecycleState]++
		}
	}
	return out, nil
}

func (service *fakeNodeService) Get(_ context.Context, id string) (node.Node, error) {
	for _, item := range service.items {
		if item.ID == id {
			return item, nil
		}
	}
	return node.Node{}, node.ErrNotFound
}

func (service *fakeNodeService) Disable(ctx context.Context, id string) (node.Node, error) {
	return service.setState(ctx, id, "disabled")
}

func (service *fakeNodeService) Enable(ctx context.Context, id string) (node.Node, error) {
	return service.setState(ctx, id, "candidate")
}

func (service *fakeNodeService) setState(_ context.Context, id, state string) (node.Node, error) {
	for index, item := range service.items {
		if item.ID == id {
			service.items[index].LifecycleState = state
			return service.items[index], nil
		}
	}
	return node.Node{}, node.ErrNotFound
}

func (service *fakeNodeService) Check(_ context.Context, id string) (node.CheckResult, error) {
	item, err := service.Get(context.Background(), id)
	if err != nil {
		return node.CheckResult{}, err
	}
	latency := 42
	return node.CheckResult{
		Node:      item,
		Success:   true,
		LatencyMS: &latency,
		CheckedAt: time.Now().UTC(),
		TestURL:   "https://example.com/generate_204",
	}, nil
}

func (service *fakeNodeService) CheckMany(ctx context.Context, ids []string) ([]node.CheckResult, error) {
	if len(ids) == 0 {
		for _, item := range service.items {
			ids = append(ids, item.ID)
		}
	}
	results := make([]node.CheckResult, 0, len(ids))
	for _, id := range ids {
		result, err := service.Check(ctx, id)
		if err != nil {
			return nil, err
		}
		results = append(results, result)
	}
	return results, nil
}

func (service *fakeNodeService) CheckManyProgress(ctx context.Context, ids []string, notify func(node.CheckProgress) error) error {
	results, err := service.CheckMany(ctx, ids)
	if err != nil {
		return err
	}
	for index, result := range results {
		if err := notify(node.CheckProgress{Completed: index + 1, Total: len(results), NodeID: result.Node.ID, Result: result}); err != nil {
			return err
		}
	}
	return nil
}

func TestNodeAPIExposesMetadataWithoutCanonicalConfig(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	statePath := filepath.Join(root, "state.json")
	if err := os.WriteFile(statePath, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	catalog, err := artifact.NewCatalog(filepath.Join(root, "artifacts"))
	if err != nil {
		t.Fatal(err)
	}
	bundles, err := bundle.NewService(catalog, []bundle.Source{{
		Name:     "state",
		Path:     statePath,
		Scope:    bundle.ScopeBackup,
		Required: true,
	}}, "test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	nodes := &fakeNodeService{items: []node.Node{{
		ID:             "node-1",
		Fingerprint:    "abc123",
		DisplayName:    "Tokyo",
		Protocol:       "vless",
		LifecycleState: "candidate",
		FirstSeenAt:    now,
		LastSeenAt:     now,
		Version:        1,
		SourceCount:    2,
	}}}
	server, err := NewServer(
		bundles,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithNodes(nodes),
	)
	if err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(server.Handler())
	defer testServer.Close()

	response, err := http.Get(testServer.URL + "/api/v1/nodes?protocol=vless&state=candidate")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}
	var raw map[string]any
	if err := json.NewDecoder(response.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"canonical", "password", "username", "uuid"} {
		if jsonContainsString(encoded, forbidden) {
			t.Fatalf("node API response contains forbidden field marker %q: %s", forbidden, encoded)
		}
	}
	items, ok := raw["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("items = %#v", raw["items"])
	}
}

func TestNodeAPILeanProjectionAndTotal(t *testing.T) {
	t.Parallel()
	nodes := &fakeNodeService{items: []node.Node{
		{ID: "node-a", Protocol: "vless", LifecycleState: "healthy"},
		{ID: "node-b", Protocol: "vless", LifecycleState: "candidate"},
		{ID: "node-c", Protocol: "trojan", LifecycleState: "healthy"},
	}}
	server, err := NewServer(
		&stubBundleService{},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithNodes(nodes),
	)
	if err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(server.Handler())
	defer testServer.Close()

	response, err := http.Get(testServer.URL + "/api/v1/nodes?view=summary&with_total=1&protocol=vless")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}
	var payload struct {
		Items []node.Node `json:"items"`
		Total *int        `json:"total"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(payload.Items))
	}
	if payload.Total == nil || *payload.Total != 2 {
		t.Fatalf("total = %v, want 2 (the filtered size, not the page size)", payload.Total)
	}
	if !nodes.lastFilter.SkipHealthChecks {
		t.Fatal("view=summary did not reach the service as SkipHealthChecks")
	}

	// Without with_total the field must stay absent: the count is opt-in.
	plain, err := http.Get(testServer.URL + "/api/v1/nodes?limit=1")
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Body.Close()
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(plain.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if _, present := raw["total"]; present {
		t.Fatal("total was returned without with_total=1")
	}
	if nodes.lastFilter.SkipHealthChecks {
		t.Fatal("the default view must stay the full projection")
	}

	invalid, err := http.Get(testServer.URL + "/api/v1/nodes?view=lean")
	if err != nil {
		t.Fatal(err)
	}
	defer invalid.Body.Close()
	if invalid.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown view status = %d, want 400", invalid.StatusCode)
	}
}

func TestNodeAPIChecksSelectedNodesInOneRequest(t *testing.T) {
	t.Parallel()
	server := newNodeTestServer(t, []node.Node{{ID: "node-a"}, {ID: "node-b"}})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/nodes", strings.NewReader(`{"node_ids":["node-b"]}`))
	request.Header.Set("Content-Type", "application/json")
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Items []node.CheckResult `json:"items"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Items) != 1 || response.Items[0].Node.ID != "node-b" {
		t.Fatalf("items = %+v", response.Items)
	}
}

func TestNodeAPIStreamsEachCompletedCheck(t *testing.T) {
	t.Parallel()
	server := newNodeTestServer(t, []node.Node{{ID: "node-a"}, {ID: "node-b"}})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/nodes?stream=1", strings.NewReader(`{"node_ids":["node-a","node-b"]}`))
	request.Header.Set("Content-Type", "application/json")
	server.Handler().ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	decoder := json.NewDecoder(recorder.Body)
	for completed := 1; completed <= 2; completed++ {
		var progress node.CheckProgress
		if err := decoder.Decode(&progress); err != nil {
			t.Fatal(err)
		}
		if progress.Completed != completed || progress.Total != 2 || progress.NodeID == "" {
			t.Fatalf("progress = %+v", progress)
		}
	}
}

func jsonContainsString(payload []byte, value string) bool {
	for index := 0; index+len(value) <= len(payload); index++ {
		match := true
		for offset := range value {
			left := payload[index+offset]
			right := value[offset]
			if left >= 'A' && left <= 'Z' {
				left += 'a' - 'A'
			}
			if right >= 'A' && right <= 'Z' {
				right += 'a' - 'A'
			}
			if left != right {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func TestNodeAPISourceCounts(t *testing.T) {
	t.Parallel()
	nodes := &fakeNodeService{items: []node.Node{
		{ID: "a", LifecycleState: "healthy", Sources: []node.Source{{SubscriptionID: "pool"}}},
		{ID: "b", LifecycleState: "quarantined", Sources: []node.Source{{SubscriptionID: "pool"}}},
	}}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithNodes(nodes))
	if err != nil {
		t.Fatal(err)
	}
	testServer := httptest.NewServer(server.Handler())
	defer testServer.Close()
	response, err := http.Get(testServer.URL + "/api/v1/nodes/sources")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload struct {
		Items []node.SourceCount `json:"items"`
		Total int                `json:"total"`
	}
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK || payload.Total != 2 || len(payload.Items) != 1 ||
		payload.Items[0].Total != 2 || payload.Items[0].States["healthy"] != 1 {
		t.Fatalf("sources = %d %+v", response.StatusCode, payload)
	}
	filtered, err := http.Get(testServer.URL + "/api/v1/nodes?source_id=pool&view=summary")
	if err != nil {
		t.Fatal(err)
	}
	filtered.Body.Close()
	if nodes.lastFilter.SourceID != "pool" {
		t.Fatalf("source_id did not reach the service: %+v", nodes.lastFilter)
	}
}

func (service *fakeNodeService) CleanupPlan(_ context.Context, criteria node.CleanupCriteria) (node.CleanupPlan, error) {
	criteria, err := node.NormalizeCleanupCriteria(criteria)
	if err != nil {
		return node.CleanupPlan{}, err
	}
	return node.CleanupPlan{DryRun: true, Criteria: criteria, Items: []node.CleanupItem{}}, nil
}

func (service *fakeNodeService) CreateCleanupPlan(ctx context.Context, criteria node.CleanupCriteria) (node.CleanupPlan, error) {
	plan, err := service.CleanupPlan(ctx, criteria)
	plan.PlanID = "cp-test"
	return plan, err
}

func (service *fakeNodeService) ConfirmCleanup(_ context.Context, planID string, request node.CleanupConfirmRequest) (node.CleanupResult, error) {
	switch {
	case planID == "cp-gone":
		return node.CleanupResult{}, node.ErrCleanupPlanNotFound
	case planID == "cp-old":
		return node.CleanupResult{}, node.ErrCleanupPlanExpired
	case !request.Confirm:
		return node.CleanupResult{}, node.ErrCleanupNotConfirmed
	}
	return node.CleanupResult{PlanID: planID, Deleted: len(request.SourceDelete), Items: []node.CleanupEntryResult{}}, nil
}

func (service *fakeNodeService) Tombstones(context.Context, int, int) ([]node.Tombstone, error) {
	return []node.Tombstone{{NodeID: "node-1"}}, nil
}

func (service *fakeNodeService) RestoreTombstone(_ context.Context, nodeID string) (node.RestoreResult, error) {
	if nodeID != "node-1" {
		return node.RestoreResult{}, node.ErrNotFound
	}
	return node.RestoreResult{NodeID: nodeID, Restored: true}, nil
}

func TestNodeCleanupConfirmRoutes(t *testing.T) {
	testServer := httptest.NewServer(newNodeTestServer(t, nil).Handler())
	defer testServer.Close()
	post := func(path, body string) (int, string) {
		response, err := http.Post(testServer.URL+path, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		data, _ := io.ReadAll(response.Body)
		return response.StatusCode, string(data)
	}
	if status, body := post("/api/v1/nodes/cleanup-plan", `{"min_failures":3,"dead_for":"48h"}`); status != http.StatusOK ||
		!strings.Contains(body, `"plan_id":"cp-test"`) || !strings.Contains(body, `"min_failures":3`) {
		t.Fatalf("POST plan = %d %s", status, body)
	}
	cases := []struct {
		path, body string
		status     int
		want       string
	}{
		{"/api/v1/nodes/cleanup/cp-1/confirm", `{"confirm":true,"source_delete":["a"]}`, http.StatusOK, `"deleted":1`},
		{"/api/v1/nodes/cleanup/cp-1/confirm", `{}`, http.StatusUnprocessableEntity, "confirmation_required"},
		{"/api/v1/nodes/cleanup/cp-gone/confirm", `{"confirm":true}`, http.StatusNotFound, "cleanup_plan_not_found"},
		{"/api/v1/nodes/cleanup/cp-old/confirm", `{"confirm":true}`, http.StatusConflict, "cleanup_plan_expired"},
		{"/api/v1/nodes/cleanup/cp-1/confirm", `{"confirm":true,"extra":1}`, http.StatusBadRequest, "invalid_request"},
		{"/api/v1/nodes/tombstones/node-1/restore", ``, http.StatusOK, `"restored":true`},
		{"/api/v1/nodes/tombstones/node-9/restore", ``, http.StatusNotFound, ""},
	}
	for _, test := range cases {
		if status, body := post(test.path, test.body); status != test.status || !strings.Contains(body, test.want) {
			t.Errorf("POST %s %s = %d %s; want %d %s", test.path, test.body, status, body, test.status, test.want)
		}
	}
	response, err := http.Get(testServer.URL + "/api/v1/nodes/tombstones?limit=5")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.StatusCode != http.StatusOK || !strings.Contains(string(data), `"node_id":"node-1"`) {
		t.Fatalf("GET tombstones = %d %s", response.StatusCode, data)
	}
	bad, err := http.Get(testServer.URL + "/api/v1/nodes/tombstones?limit=0")
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("limit=0 status %d", bad.StatusCode)
	}
}

func TestNodeCleanupPlanReadsCriteria(t *testing.T) {
	testServer := httptest.NewServer(newNodeTestServer(t, nil).Handler())
	defer testServer.Close()
	response, err := http.Get(testServer.URL + "/api/v1/nodes/cleanup-plan?min_failures=3&dead_for=48")
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var plan node.CleanupPlan
	if err := json.NewDecoder(response.Body).Decode(&plan); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("status %d, %v", response.StatusCode, err)
	}
	if !plan.DryRun || plan.Criteria.MinFailures != 3 || plan.Criteria.DeadForText != "48h0m0s" {
		t.Fatalf("plan = %+v", plan)
	}
	for _, query := range []string{"min_failures=x", "min_failures=0&dead_for=1m", "dead_for=soon"} {
		bad, err := http.Get(testServer.URL + "/api/v1/nodes/cleanup-plan?" + query)
		if err != nil {
			t.Fatal(err)
		}
		bad.Body.Close()
		if bad.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: status %d, want 422", query, bad.StatusCode)
		}
	}
	request, _ := http.NewRequest(http.MethodDelete, testServer.URL+"/api/v1/nodes/cleanup-plan", nil)
	deleted, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	deleted.Body.Close()
	if deleted.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("DELETE status %d, want 405", deleted.StatusCode)
	}
}
