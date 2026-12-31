package main

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ---- /api/v1 server routes of the 中转 page: listeners, shared inbound settings, docker access, unified entry ----

type relay struct {
	listeners []obj
	settings  obj
	tenants   []obj
	slots     []obj
	creds     map[string][2]string // listener id -> username, password (the share export carries them)
	usage     map[string]usageFake // 最近使用 (relay_usage.go)
	seq       int
}

func newRelay() *relay {
	r := &relay{creds: map[string][2]string{}}
	add := func(id, name, kind, bind string, port int, group string, auth bool, extra obj) {
		l := obj{"id": id, "name": name, "kind": kind, "bind_address": bind, "port": port, "proxy_group_id": group,
			"auth_configured": auth, "transport": obj{"type": ""}, "public_endpoint": obj{"host": "", "port": 0, "tls": false},
			"share_path": "/sub/tok" + id, "enabled": true, "version": 1}
		for k, v := range extra {
			l[k] = v
		}
		if auth {
			r.creds[id] = [2]string{strings.TrimPrefix(id, "l_") + "user", "p@ss-" + id}
		}
		r.listeners = append(r.listeners, l)
	}
	add("l_1", "美国落地入口", "mixed", "127.0.0.1", 20101, "grp_2", true, nil)
	add("l_2", "亚洲 SOCKS", "socks", "0.0.0.0", 20102, "grp_1", true, nil)
	add("l_3", "测试 HTTP", "http", "127.0.0.1", 20103, "grp_3", false, obj{"share_path": ""})
	add("l_4", "家宽 VLESS", "vless", "127.0.0.1", 20104, "grp_1", true, obj{"transport": obj{"type": "ws", "ws_path": "/__hx-proxy__/home"}})
	add("l_5", "亚洲自动 共享", "mixed", "0.0.0.0", 7890, "grp_1", true, obj{"shared_inbound": "standard"})
	add("l_6", "兜底 共享", "http", "0.0.0.0", 7890, "grp_3", true, obj{"shared_inbound": "standard"})
	add("l_7", "美国落地入口 · Docker", "mixed", "172.17.0.1", 17890, "grp_2", true, obj{"docker_access_for": "l_1"})
	add("l_agg", "hx-shared-inbound-standard", "mixed", "0.0.0.0", 7890, "grp_1", false, obj{"shared_inbound": "standard", "shared_inbound_aggregate": true, "share_path": ""})
	r.creds["l_5"] = [2]string{"asia", "k3y-asia"}
	r.creds["l_6"] = [2]string{"fallback", "k3y-fb"}
	r.addUsageRows()
	r.settings = obj{"log_retention_days": 30, "shared_inbound": obj{"mode": "shared", "mixed_bind_address": "127.0.0.1", "mixed_port": 7890, "ws_port": 7891}}
	r.tenants = []obj{
		{"id": "t_1", "name": "alice", "pools": []string{"sub", "subresi", "group:亚洲自动"}, "resi_quota_bytes": 0, "resi_used_bytes": 0,
			"total_bytes": 3_400_000_000, "enabled": true, "note": "爬虫", "version": 2},
		{"id": "t_2", "name": "ci", "pools": []string{"resi"}, "resi_quota_bytes": 5 << 30, "resi_used_bytes": 1_250_000_000,
			"total_bytes": 1_300_000_000, "enabled": false, "note": "", "version": 1},
	}
	exp := time.Now().Add(25 * time.Minute).UTC().Format(time.RFC3339)
	r.slots = []obj{
		{"tenant": "t_1", "slot": "job1", "binding": obj{"NodeID": "n3", "BoundAt": exp, "ExpiresAt": exp, "LostAt": "0001-01-01T00:00:00Z", "Rebinds": 0}},
		{"tenant": "t_1", "slot": "job2", "binding": obj{"NodeID": "n4", "BoundAt": exp, "ExpiresAt": exp, "LostAt": "0001-01-01T00:00:00Z", "Rebinds": 2}},
	}
	return r
}

func (r *relay) find(id string) obj {
	for _, l := range r.listeners {
		if l["id"] == id {
			return l
		}
	}
	return nil
}

func (s *server) relayRoutes(m *http.ServeMux, locked func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc) {
	r := s.relay
	m.HandleFunc("GET "+serverPrefix+"/listeners", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, obj{"items": r.listeners}) }))
	m.HandleFunc("PUT "+serverPrefix+"/listeners/{id}", locked(func(w http.ResponseWriter, q *http.Request) {
		l := r.find(q.PathValue("id"))
		if l == nil {
			writeErr(w, 404, "not_found", "listener not found")
			return
		}
		body := decode(q)
		if v, _ := body["version"].(float64); int(v) != l["version"].(int) {
			writeErr(w, 409, "conflict", "listener version changed")
			return
		}
		bind, _ := body["bind_address"].(string)
		if ip := net.ParseIP(bind); ip == nil || (!ip.IsLoopback() && l["auth_configured"] != true) {
			writeErr(w, 422, "invalid_listener", "non-loopback listeners require username/password authentication")
			return
		}
		if body["node_id"] != l["node_id"] && l["node_id"] != nil {
			writeErr(w, 400, "invalid_request", "node pin dropped")
			return
		}
		l["bind_address"], l["version"] = bind, l["version"].(int)+1
		writeJSON(w, l)
	}))
	m.HandleFunc("POST "+serverPrefix+"/listeners/{id}/rotate-share", locked(func(w http.ResponseWriter, q *http.Request) {
		l := r.find(q.PathValue("id"))
		if l == nil || l["share_path"] == "" {
			writeErr(w, 404, "not_found", "listener not found")
			return
		}
		r.seq++
		l["share_path"] = fmt.Sprintf("/sub/tok%s-%d", l["id"], r.seq)
		writeJSON(w, l)
	}))
	m.HandleFunc("GET /sub/{token}", locked(func(w http.ResponseWriter, q *http.Request) {
		for _, l := range r.listeners {
			if l["share_path"] == "/sub/"+q.PathValue("token") {
				scheme := map[string]string{"socks": "socks5", "http": "http", "mixed": "http"}[l["kind"].(string)]
				if scheme == "" {
					scheme = l["kind"].(string)
				}
				c := r.creds[l["id"].(string)]
				u := url.URL{Scheme: scheme, User: url.UserPassword(c[0], c[1]), Host: fmt.Sprintf("127.0.0.1:%d", l["port"]), Fragment: l["name"].(string)}
				fmt.Fprintln(w, u.String())
				return
			}
		}
		http.NotFound(w, q)
	}))
	m.HandleFunc("GET "+serverPrefix+"/listeners/{id}/docker-access", locked(func(w http.ResponseWriter, q *http.Request) {
		writeJSON(w, r.dockerAccess(q.PathValue("id")))
	}))
	m.HandleFunc("POST "+serverPrefix+"/listeners/{id}/docker-access", locked(func(w http.ResponseWriter, q *http.Request) {
		id := q.PathValue("id")
		if a := r.dockerAccess(id); a["state"] != "needs_entry" {
			writeErr(w, 409, "conflict", "no plan to apply")
			return
		}
		r.listeners = append(r.listeners, obj{"id": "l_d" + id, "name": r.find(id)["name"].(string) + " · Docker", "kind": "mixed",
			"bind_address": "172.17.0.1", "port": 17891, "proxy_group_id": r.find(id)["proxy_group_id"], "auth_configured": true,
			"transport": obj{"type": ""}, "public_endpoint": obj{}, "share_path": "/sub/tokl_d" + id, "docker_access_for": id, "enabled": true, "version": 1})
		r.creds["l_d"+id] = [2]string{"dock", "rnd-" + id}
		writeJSON(w, r.dockerAccess(id))
	}))
	m.HandleFunc("GET "+serverPrefix+"/settings", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, r.settings) }))
	m.HandleFunc("PUT "+serverPrefix+"/settings", locked(func(w http.ResponseWriter, q *http.Request) {
		body := decode(q)
		if _, ok := body["log_retention_days"]; !ok {
			writeErr(w, 400, "invalid_request", "partial settings document")
			return
		}
		r.settings = body
		writeJSON(w, r.settings)
	}))
	s.entryRoutes(m, locked)
	s.relayEditRoutes(m, locked)
	s.relayUsageRoutes(m, locked)
}

func (r *relay) dockerAccess(id string) obj {
	l := r.find(id)
	out := obj{"listener_id": id, "bridges": []obj{{"interface": "docker0", "address": "172.17.0.1"}}, "gateway": "172.17.0.1", "revocable": false, "client_landing": false}
	for _, e := range r.listeners {
		if e["docker_access_for"] == id {
			out["state"], out["reason"], out["revocable"] = "ready", "companion_entry", true
			out["entry"] = obj{"listener_id": e["id"], "kind": "mixed", "share_path": e["share_path"], "host": "172.17.0.1", "port": e["port"], "schemes": []string{"http", "socks5h"}, "companion": true}
			return out
		}
	}
	switch {
	case l == nil:
		out["state"], out["reason"] = "blocked", "no_share_export"
	case l["kind"] == "vless":
		out["state"], out["reason"] = "blocked", "websocket_protocol"
	case l["auth_configured"] != true:
		out["state"], out["reason"] = "blocked", "missing_auth"
	default:
		out["state"], out["reason"] = "needs_entry", "loopback_bind"
		out["plan"] = obj{"id": "plan-" + id, "placement": "bridge", "name": l["name"].(string) + " · Docker", "kind": "mixed",
			"bind_address": "172.17.0.1", "port": 17891, "dial_host": "172.17.0.1", "gateway": "172.17.0.1", "new_port": true}
	}
	return out
}

func (s *server) entryRoutes(m *http.ServeMux, locked func(func(http.ResponseWriter, *http.Request)) http.HandlerFunc) {
	r := s.relay
	tenant := func(id string) obj {
		for _, t := range r.tenants {
			if t["id"] == id {
				return t
			}
		}
		return nil
	}
	m.HandleFunc("GET "+serverPrefix+"/entry", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"listen": "0.0.0.0:7880", "hub_address": "127.0.0.1:27890", "exit_probe": false,
			"pools": obj{"sub": 6, "subresi": 1, "resi": 2}, "groups": []string{"亚洲自动", "美国落地"}, "gateways": []string{},
			"connections": obj{"active": 3, "served": 418, "failed": 2}})
	})
	m.HandleFunc("GET "+serverPrefix+"/entry/tenants", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, obj{"items": r.tenants}) }))
	m.HandleFunc("PUT "+serverPrefix+"/entry/tenants/{id}", locked(func(w http.ResponseWriter, q *http.Request) {
		t := tenant(q.PathValue("id"))
		if t == nil {
			writeErr(w, 404, "not_found", "tenant not found")
			return
		}
		body := decode(q)
		if v, _ := body["version"].(float64); int(v) != t["version"].(int) {
			writeErr(w, 409, "conflict", "tenant version changed")
			return
		}
		if on, ok := body["enabled"].(bool); ok {
			t["enabled"] = on
		}
		if body["pools"] != nil {
			pools, msg := tenantPools(body["pools"])
			if msg != "" {
				writeErr(w, 422, "invalid_tenant", msg)
				return
			}
			t["pools"] = pools
		}
		if note, ok := body["note"].(string); ok {
			t["note"] = strings.TrimSpace(note)
		}
		if quota, ok := body["resi_quota_bytes"].(float64); ok {
			t["resi_quota_bytes"] = max(int64(quota), 0)
		}
		t["version"] = t["version"].(int) + 1
		out := obj{}
		for k, v := range t {
			out[k] = v
		}
		if body["rotate_secret"] == true {
			r.seq++
			t["share"] = fmt.Sprintf("%016x", 0xbeef00+r.seq)
			out["secret"] = fmt.Sprintf("Zq%04dHx7rW2mPa9", r.seq)
		}
		writeJSON(w, out)
	}))
	m.HandleFunc("GET "+serverPrefix+"/entry/tenants/{id}/share", locked(func(w http.ResponseWriter, q *http.Request) {
		t := tenant(q.PathValue("id"))
		if t == nil {
			writeErr(w, 404, "not_found", "tenant not found")
			return
		}
		token, _ := t["share"].(string)
		if token == "" {
			token = fmt.Sprintf("%016x", 0xbeef00)
		}
		writeJSON(w, obj{"path": "/entry/sub/" + t["id"].(string) + "/" + token})
	}))
	m.HandleFunc("GET "+serverPrefix+"/entry/slots", locked(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, obj{"nodes": r.slots, "residential": []obj{}})
	}))
	m.HandleFunc("DELETE "+serverPrefix+"/entry/slots/{tenant}/{slot}", locked(func(w http.ResponseWriter, q *http.Request) {
		for i, x := range r.slots {
			if x["tenant"] == q.PathValue("tenant") && x["slot"] == q.PathValue("slot") {
				r.slots = append(r.slots[:i], r.slots[i+1:]...)
				break
			}
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}
