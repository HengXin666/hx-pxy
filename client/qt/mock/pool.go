package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// ---- /api/v1 server routes (节点 and 出口 pages): node pool, proxy groups ----

const serverPrefix = "/api/v1"

type pool struct {
	mu       sync.Mutex
	subs     []obj
	nodes    []obj
	groups   []obj
	now      map[string]string // group id -> selected member
	seq      int
	rules    obj
	provs    []obj
	channels []obj
}

func newPool() *pool {
	p := &pool{now: map[string]string{}}
	p.subs = []obj{
		{"id": "sub_1", "name": "良心云", "source_type": "remote", "source_class": "subscription", "enabled": true, "consecutive_failures": 0},
		{"id": "sub_2", "name": "手动节点", "source_type": "inline", "source_class": "subscription", "enabled": true, "consecutive_failures": 0},
	}
	names := []string{"🇭🇰香港 01", "🇭🇰香港 02", "🇯🇵东京 01", "🇸🇬新加坡 01", "🇺🇸洛杉矶 01", "🇺🇸洛杉矶 02"}
	for i, n := range names {
		p.nodes = append(p.nodes, obj{"id": fmt.Sprintf("n%d", i+1), "display_name": n, "protocol": "vless",
			"fingerprint": fmt.Sprintf("%016x", 0xa0+i) + "ffff", "lifecycle_state": "healthy", "last_latency_ms": 80 + 37*i,
			"sources": []obj{{"subscription_id": "sub_1", "subscription_name": "良心云"}}})
	}
	p.nodes = append(p.nodes, obj{"id": "n9", "display_name": "root@203.0.113.8", "protocol": "ssh",
		"fingerprint": "00000000000000ffffff", "lifecycle_state": "candidate", "sources": []obj{{"subscription_id": "sub_2", "subscription_name": "手动节点"}}})
	spec := func(extra obj) obj {
		s := obj{"node_ids": []string{}, "include_direct": false}
		for k, v := range extra {
			s[k] = v
		}
		return s
	}
	p.groups = []obj{
		{"id": "grp_1", "name": "亚洲自动", "type": "subscription", "strategy": "url-test", "enabled": true, "version": 2, "empty_behavior": "fail-closed",
			"source_spec": spec(obj{"subscription_ids": []string{"sub_1"}, "regions": []string{"hk", "jp", "sg"}, "limit": 4,
				"test_url": "http://cp.cloudflare.com/generate_204", "interval_seconds": 300})},
		{"id": "grp_2", "name": "美国落地", "type": "custom", "strategy": "manual", "enabled": true, "version": 1, "empty_behavior": "fail-closed",
			"dialer_proxy_group_id": "grp_1", "source_spec": spec(obj{"node_ids": []string{"n5", "n6"}})},
		{"id": "grp_3", "name": "兜底", "type": "custom", "strategy": "fallback", "enabled": true, "version": 1, "empty_behavior": "direct",
			"source_spec": spec(obj{"group_ids": []string{"grp_1", "grp_2"}, "include_direct": true,
				"test_url": "https://www.gstatic.com/generate_204", "interval_seconds": 120})},
		{"id": "grp_4", "name": "美国住宅", "type": "residential", "strategy": "url-test", "enabled": false, "version": 1, "empty_behavior": "fail-closed",
			"source_spec": spec(obj{"subscription_ids": []string{"sub_2"}, "test_url": "http://cp.cloudflare.com/generate_204", "interval_seconds": 600})},
	}
	p.now["grp_2"] = memberName(p.nodes[4])
	p.seedMisc()
	return p
}

func memberName(n obj) string { return "hx-node-" + n["fingerprint"].(string)[:16] }

func (p *pool) group(id string) obj {
	for _, g := range p.groups {
		if g["id"] == id {
			return g
		}
	}
	return nil
}

// members resolves a group's spec against the mock pool, like proxygroup.Service.Members
func (p *pool) members(g obj) []string {
	spec := g["source_spec"].(obj)
	out := []string{}
	ids := map[string]bool{}
	for _, id := range asStrings(spec["node_ids"]) {
		ids[id] = true
	}
	subs := map[string]bool{}
	for _, id := range asStrings(spec["subscription_ids"]) {
		for _, s := range p.subs {
			if s["id"] == id {
				subs[s["name"].(string)] = true
			}
		}
	}
	for _, n := range p.nodes {
		from := false
		for _, src := range n["sources"].([]obj) {
			from = from || subs[src["subscription_name"].(string)]
		}
		if ids[n["id"].(string)] || from {
			out = append(out, memberName(n))
		}
	}
	for _, id := range asStrings(spec["group_ids"]) {
		if ref := p.group(id); ref != nil {
			out = append(out, ref["name"].(string))
		}
	}
	if spec["include_direct"] == true {
		out = append(out, "DIRECT")
	}
	return out
}

func asStrings(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		out := make([]string, 0, len(t))
		for _, x := range t {
			s, _ := x.(string)
			out = append(out, s)
		}
		return out
	}
	return nil
}

func decode(r *http.Request) obj {
	body := obj{}
	_ = json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(&body)
	return body
}

// addPool adds n mostly dead scraped nodes split over three pool sources (-pool N): the 节点 page shows each
// source as one row and lists its nodes only when opened.
func (p *pool) addPool(n int) {
	sources := []struct {
		id, name string
		share    int // percent of n
	}{{"sub_pool", "proxyscrape", 50}, {"sub_nm", "nm-datacenter", 35}, {"sub_sm", "shadowmere", 15}}
	i := 0
	for k, src := range sources {
		p.subs = append(p.subs, obj{"id": src.id, "name": src.name, "source_type": "remote", "source_class": "pool", "enabled": true, "consecutive_failures": 0})
		end := i + n*src.share/100
		if k == len(sources)-1 {
			end = n
		}
		for ; i < end; i++ {
			state, latency := "quarantined", 0
			if i%40 == 0 {
				state, latency = "healthy", 120+i%600
			}
			p.nodes = append(p.nodes, obj{"id": fmt.Sprintf("p%d", i), "display_name": fmt.Sprintf("socks5 198.51.%d.%d:%d", i/250%250, i%250, 1080+i%900),
				"protocol": "socks5", "lifecycle_state": state, "last_latency_ms": latency,
				"sources": []obj{{"subscription_id": src.id, "subscription_name": src.name}}})
		}
	}
}

func nodeIn(n obj, source string) bool {
	for _, s := range n["sources"].([]obj) {
		if s["subscription_id"] == source {
			return true
		}
	}
	return false
}

// nodePage answers GET /nodes with source_id, search, offset, limit and with_total like hx-pxyd.
func (p *pool) nodePage(r *http.Request) obj {
	q := r.URL.Query()
	matched := []obj{}
	for _, n := range p.nodes {
		if src := q.Get("source_id"); src != "" && !nodeIn(n, src) {
			continue
		}
		if s := q.Get("search"); s != "" && !strings.Contains(strings.ToLower(fmt.Sprint(n["display_name"])), strings.ToLower(s)) {
			continue
		}
		matched = append(matched, n)
	}
	offset, limit := 0, 200
	fmt.Sscan(q.Get("offset"), &offset)
	fmt.Sscan(q.Get("limit"), &limit)
	page := []obj{}
	if offset < len(matched) {
		page = matched[offset:min(len(matched), offset+limit)]
	}
	out := obj{"items": page, "offset": offset, "limit": limit}
	if q.Get("with_total") == "1" {
		out["total"] = len(matched)
	}
	return out
}

func (p *pool) sourceCounts() obj {
	items := []obj{}
	for _, sub := range p.subs {
		id := fmt.Sprint(sub["id"])
		states, total := obj{}, 0
		for _, n := range p.nodes {
			if nodeIn(n, id) {
				total++
				k := fmt.Sprint(n["lifecycle_state"])
				c, _ := states[k].(int)
				states[k] = c + 1
			}
		}
		if total > 0 {
			items = append(items, obj{"source_id": id, "total": total, "states": states})
		}
	}
	return obj{"items": items, "total": len(p.nodes)}
}

func (s *server) poolRoutes(m *http.ServeMux) {
	p := s.pool
	locked := func(fn func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			p.mu.Lock()
			defer p.mu.Unlock()
			fn(w, r)
		}
	}
	m.HandleFunc("GET "+serverPrefix+"/subscriptions", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, obj{"items": p.subs}) }))
	m.HandleFunc("GET "+serverPrefix+"/nodes", locked(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, p.nodePage(r)) }))
	m.HandleFunc("GET "+serverPrefix+"/nodes/sources", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, p.sourceCounts()) }))
	m.HandleFunc("GET "+serverPrefix+"/proxy-groups", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, obj{"items": p.groups}) }))
	m.HandleFunc("POST "+serverPrefix+"/proxy-groups", func(w http.ResponseWriter, r *http.Request) {
		body := decode(r)
		name := strings.TrimSpace(fmt.Sprint(body["name"]))
		s.mu.Lock()
		clash := s.find(name) != nil || s.nodes[name] != nil
		s.mu.Unlock()
		p.mu.Lock()
		defer p.mu.Unlock()
		if clash { // the active profile owns this name: the client layer refuses to shadow it
			writeErr(w, 422, "name_conflict", fmt.Sprintf("proxy group %q is already defined by the active profile", name))
			return
		}
		for _, g := range p.groups {
			if g["name"] == name {
				writeErr(w, 409, "conflict", "proxy group name already exists")
				return
			}
		}
		p.seq++
		spec, _ := body["source_spec"].(map[string]any)
		g := obj{"id": fmt.Sprintf("grp_new%d", p.seq), "name": name, "type": "subscription", "strategy": body["strategy"],
			"enabled": true, "version": 1, "empty_behavior": "fail-closed", "source_spec": obj(spec)}
		if d, ok := body["dialer_proxy_group_id"].(string); ok && d != "" {
			g["dialer_proxy_group_id"] = d
		}
		p.groups = append(p.groups, g)
		w.WriteHeader(http.StatusCreated)
		writeJSON(w, g)
	})
	m.HandleFunc("PUT "+serverPrefix+"/proxy-groups/{id}", locked(func(w http.ResponseWriter, r *http.Request) {
		g := p.group(r.PathValue("id"))
		if g == nil {
			writeErr(w, 404, "not_found", "proxy group not found")
			return
		}
		body := decode(r)
		g["enabled"] = body["enabled"] == true
		g["version"] = g["version"].(int) + 1
		writeJSON(w, g)
	}))
	m.HandleFunc("DELETE "+serverPrefix+"/proxy-groups/{id}", locked(func(w http.ResponseWriter, r *http.Request) {
		for i, g := range p.groups {
			if g["id"] == r.PathValue("id") {
				p.groups = append(p.groups[:i], p.groups[i+1:]...)
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		writeErr(w, 404, "not_found", "proxy group not found")
	}))
	m.HandleFunc("GET "+serverPrefix+"/proxy-groups/{id}/members", locked(func(w http.ResponseWriter, r *http.Request) {
		g := p.group(r.PathValue("id"))
		if g == nil {
			writeErr(w, 404, "not_found", "proxy group not found")
			return
		}
		members := p.members(g)
		now := p.now[g["id"].(string)]
		if now == "" && len(members) > 0 {
			now = members[0]
		}
		writeJSON(w, obj{"group_id": g["id"], "name": g["name"], "selectable": g["strategy"] == "manual", "strategy": g["strategy"],
			"count": len(members), "members": members, "now": now})
	}))
	m.HandleFunc("PUT "+serverPrefix+"/proxy-groups/{id}/selection", locked(func(w http.ResponseWriter, r *http.Request) {
		g := p.group(r.PathValue("id"))
		if g == nil || g["strategy"] != "manual" {
			writeErr(w, 409, "group_not_selectable", "group picks its own member")
			return
		}
		proxy := fmt.Sprint(decode(r)["proxy"])
		p.now[g["id"].(string)] = proxy
		writeJSON(w, obj{"ok": true, "group": g["name"], "now": proxy})
	}))
	s.poolMiscRoutes(m, locked)
	s.residentialEditRoutes(m, locked)
	s.relayRoutes(m, locked)
}
