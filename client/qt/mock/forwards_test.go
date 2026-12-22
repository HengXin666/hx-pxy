package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newForwardsMock(t *testing.T) (*server, http.Handler) {
	t.Helper()
	s := &server{token: "tkn", subs: map[chan [2]string]map[string]bool{}, forwards: newForwards()}
	mux := http.NewServeMux()
	s.forwardRoutes(mux)
	return s, s.auth(mux)
}

func call(t *testing.T, h http.Handler, method, path, body string, rev uint64) (*httptest.ResponseRecorder, obj) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer tkn")
	req.Header.Set("Content-Type", "application/json")
	if rev != ^uint64(0) {
		req.Header.Set("If-Match", strconv.FormatUint(rev, 10))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	out := obj{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestMockForwards(t *testing.T) {
	s, h := newForwardsMock(t)
	none := ^uint64(0)
	rec, list := call(t, h, "GET", prefix+"/forwards", "", none)
	if rec.Code != 200 || len(list["forwards"].([]any)) != 3 {
		t.Fatalf("list: %d %v", rec.Code, list)
	}
	if rec, _ := call(t, h, "POST", prefix+"/forwards", `{"target":"x","localPort":1,"remotePort":2}`, 5); rec.Code != 409 {
		t.Fatalf("stale If-Match: %d", rec.Code)
	}
	if rec, out := call(t, h, "POST", prefix+"/forwards", `{"target":"x","localPort":18888,"remotePort":2}`, 0); rec.Code != 409 ||
		out["error"].(map[string]any)["code"] != "forward_port_taken" {
		t.Fatalf("taken port: %d %v", rec.Code, out)
	}
	rec, created := call(t, h, "POST", prefix+"/forwards", `{"target":"web","localPort":18080,"remotePort":80}`, 0)
	if rec.Code != 200 || created["status"].(map[string]any)["state"] != "starting" || s.revision != 1 {
		t.Fatalf("create: %d %v rev %d", rec.Code, created, s.revision)
	}
	id := created["id"].(string)
	if rec, out := call(t, h, "POST", prefix+"/forwards/pf_grafana/restart", `{}`, none); rec.Code != 400 {
		t.Fatalf("restart disabled: %d %v", rec.Code, out)
	}
	time.Sleep(mockStartDelay + 300*time.Millisecond)
	s.mu.Lock()
	_, item := s.forwards.find(id)
	state := item["status"].(obj)["state"]
	s.mu.Unlock()
	if state != "running" {
		t.Fatalf("after start delay: %v", state)
	}

	_, scan := call(t, h, "POST", prefix+"/forwards/import-systemd", `{}`, none)
	if scan["actionable"] != float64(2) {
		t.Fatalf("scan: %v", scan)
	}
	rec, adopted := call(t, h, "POST", prefix+"/forwards/adopt-systemd", `{"units":["vm-fwd-18787.service","pg-tunnel.service"]}`, 1)
	results := adopted["results"].([]any)
	if rec.Code != 200 || len(results) != 2 || results[0].(map[string]any)["ok"] != true ||
		results[1].(map[string]any)["rolledBack"] != true || s.revision != 2 {
		t.Fatalf("adopt: %d %v rev %d", rec.Code, adopted, s.revision)
	}
	if rec, _ := call(t, h, "DELETE", prefix+"/forwards/"+id, "", 2); rec.Code != 200 || len(s.forwards.items) != 4 {
		t.Fatalf("delete: %d, %d items", rec.Code, len(s.forwards.items))
	}
}
