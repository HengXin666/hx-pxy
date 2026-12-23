package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ---- /api/v1/remotes: the 服务器 page's registry, its test, and the passthrough to a remote ----
// A remote that tests ok answers its passthrough with this mock's own server routes, so switching the window to it
// shows real pages; any other remote answers 502 remote_unreachable.

type remotes struct {
	mu    sync.Mutex
	items []obj
	tests map[string]obj
	seq   int
}

var fullFeatures = []string{"alerts", "auth", "dataplane", "docker-access", "entry", "events", "listeners", "logs", "nodes",
	"overview", "proxy-groups", "proxy-services", "residential", "routing-rules", "settings", "subscriptions", "system-update",
	"terminal", "traffic"}

func newRemotes() *remotes {
	return &remotes{
		items: []obj{
			{"id": "remote-tokyo", "name": "东京 VPS", "transport": "https", "url": "https://pxy.tokyo.example.com", "api_key_masked": "hxk_****9f2c"},
			{"id": "remote-nas", "name": "家里 NAS", "transport": "ssh", "api_key_masked": "hxk_****71ab",
				"ssh": obj{"host": "nas", "user": "hx", "port": 2222, "remote_port": 19090}},
			{"id": "remote-old", "name": "旧香港机", "transport": "https", "url": "https://hk.example.com", "api_key_masked": ""},
		},
		tests: map[string]obj{
			"remote-tokyo": {"ok": true, "latency_ms": 48, "version": "1.9.0", "profile": "server", "features": fullFeatures,
				"dataplane": obj{"state": "running", "running": true, "version": "Mihomo Meta v1.19.29 linux amd64"},
				"today":     obj{"upload_bytes": 1_288_490_188, "download_bytes": 19_756_849_561}},
			"remote-nas": {"ok": true, "latency_ms": 12, "version": "1.8.4", "profile": "server", "features": fullFeatures,
				"dataplane": obj{"state": "stopped", "running": false, "version": ""},
				"today":     obj{"upload_bytes": 3_145_728, "download_bytes": 52_428_800}},
			"remote-old": {"ok": false, "code": "version_skew", "message": "remote hx-pxyd 1.2.0 does not report features; update it", "latency_ms": 210, "version": "1.2.0"},
		},
	}
}

func (rs *remotes) find(id string) obj {
	for _, r := range rs.items {
		if r["id"] == id {
			return r
		}
	}
	return nil
}

func (s *server) remoteRoutes(m *http.ServeMux) {
	rs := s.remotes
	locked := func(fn func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			rs.mu.Lock()
			defer rs.mu.Unlock()
			fn(w, r)
		}
	}
	m.HandleFunc("GET "+serverPrefix+"/system/info", func(w http.ResponseWriter, r *http.Request) {
		// mcp as hx-pxyd advertises it (CLIENT_API §1.1): no secret, the token stays in tokenFile
		mcp := obj{"url": "http://" + r.Host + serverPrefix + "/mcp", "auth": "bearer", "tokenFile": s.tokenFile,
			"skill":      "https://github.com/HengXin666/hx-pxy/blob/main/skills/hx-pxy/SKILL.md",
			"lastCallAt": time.Now().Add(-3 * time.Minute).UTC().Format(time.RFC3339)}
		// api_level, capabilities and schema as hx-pxyd advertises them (#111)
		schema := obj{"version": 46, "supported": 46}
		if s.schemaNew {
			schema["version"] = 48
		}
		writeJSON(w, obj{"application": "HX-Pxy", "version": s.version, "profile": "server",
			"features": append([]string{"client", "remotes", "forwards"}, fullFeatures...), "mcp": mcp,
			"api_level": 2, "capabilities": []string{"client.forwards", "client.restart-event", "handover"},
			"schema": schema, "schema_newer": s.schemaNew})
	})
	m.HandleFunc("GET "+serverPrefix+"/remotes", locked(func(w http.ResponseWriter, _ *http.Request) {
		items := make([]obj, 0, len(rs.items))
		for _, r := range rs.items {
			view := obj{}
			for k, v := range r {
				view[k] = v
			}
			if t, ok := rs.tests[r["id"].(string)]; ok {
				view["last_test"] = t
			}
			items = append(items, view)
		}
		writeJSON(w, obj{"items": items})
	}))
	m.HandleFunc("POST "+serverPrefix+"/remotes", locked(func(w http.ResponseWriter, q *http.Request) {
		body := decode(q)
		name, _ := body["name"].(string)
		for _, r := range rs.items {
			if r["name"] == name {
				writeErr(w, 409, "conflict", "a remote with this name already exists")
				return
			}
		}
		transport, _ := body["transport"].(string)
		url, _ := body["url"].(string)
		if transport == "https" && !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://127.0.0.1") {
			writeErr(w, 422, "validation_failed", "invalid remote: url scheme must be https")
			return
		}
		rs.seq++
		created := obj{"id": fmt.Sprintf("remote-new%d", rs.seq), "name": name, "transport": transport, "api_key_masked": ""}
		if key, _ := body["api_key"].(string); len(key) > 4 {
			created["api_key_masked"] = "hxk_****" + key[len(key)-4:]
		}
		if transport == "ssh" {
			created["ssh"] = body["ssh"]
		} else {
			created["url"] = url
		}
		rs.items = append(rs.items, created)
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, created)
	}))
	m.HandleFunc("DELETE "+serverPrefix+"/remotes/{id}", locked(func(w http.ResponseWriter, q *http.Request) {
		for i, r := range rs.items {
			if r["id"] == q.PathValue("id") {
				rs.items = append(rs.items[:i], rs.items[i+1:]...)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		writeErr(w, 404, "not_found", "remote not found")
	}))
	m.HandleFunc("POST "+serverPrefix+"/remotes/{id}/test", locked(func(w http.ResponseWriter, q *http.Request) {
		id := q.PathValue("id")
		if rs.find(id) == nil {
			writeErr(w, 404, "not_found", "remote not found")
			return
		}
		t, ok := rs.tests[id]
		if !ok {
			t = obj{"ok": false, "code": "unreachable", "message": "dial tcp: connection refused", "latency_ms": 0}
			rs.tests[id] = t
		}
		writeJSON(w, t)
	}))
	m.HandleFunc(serverPrefix+"/remotes/{id}/api/{path...}", func(w http.ResponseWriter, q *http.Request) {
		rs.mu.Lock()
		t := rs.tests[q.PathValue("id")]
		rs.mu.Unlock()
		if t == nil || t["ok"] != true {
			writeErr(w, 502, "remote_unreachable", "remote is not reachable")
			return
		}
		if s.remotePassthrough(w, q, q.PathValue("id"), q.PathValue("path")) {
			return
		}
		forwarded := q.Clone(q.Context())
		forwarded.URL.Path = serverPrefix + "/" + q.PathValue("path")
		forwarded.URL.RawPath = ""
		m.ServeHTTP(w, forwarded)
	})
}
