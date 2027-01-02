package main

import (
	"net/http"
	"strconv"
	"strings"
)

// 规则拓扑 (CLIENT_API §3.4.3, §3.4.4): the seeded rules in config spelling with their targets, hits from the fake
// connections, retarget as an in-memory map and the user's node groups as ordinary groups, plus the paged members
// route (§3.3.2) the picker searches.

var configTypes = map[string]string{"DomainSuffix": "DOMAIN-SUFFIX", "Domain": "DOMAIN", "DomainKeyword": "DOMAIN-KEYWORD",
	"IPCIDR": "IP-CIDR", "GeoIP": "GEOIP", "GeoSite": "GEOSITE", "RuleSet": "RULE-SET", "ProcessName": "PROCESS-NAME", "Match": "MATCH"}

type topoState struct {
	retarget map[string]string // rule text without its target -> new target
	user     []obj             // node groups: name, type, proxies, url, interval, tolerance, strategy
}

func (s *server) topo() *topoState {
	if s.topoData == nil {
		s.topoData = &topoState{retarget: map[string]string{}}
	}
	return s.topoData
}

func hitKeyOf(t, payload string) string {
	return strings.ToLower(strings.ReplaceAll(t, "-", "")) + "," + payload
}

func (s *server) targetKindOf(target string) string {
	u := strings.ToUpper(target)
	switch {
	case u == "DIRECT":
		return "direct"
	case strings.HasPrefix(u, "REJECT"):
		return "reject"
	case s.find(target) != nil:
		return "group"
	}
	if _, ok := s.nodes[target]; ok {
		return "node"
	}
	return "missing"
}

// topologyRules lists every rule in match order with its live hits.
func (s *server) topologyRules() []obj {
	hits, rates := map[string]int{}, map[string]int64{}
	for _, c := range s.conns {
		k := hitKeyOf(c.Rule, c.RulePayload)
		hits[k]++
		rates[k] += c.UpSpeed + c.DownSpeed
	}
	seen := map[string]bool{}
	out := make([]obj, 0, len(s.rules))
	for i, r := range s.rules {
		t := configTypes[r["type"].(string)]
		if t == "" {
			t = strings.ToUpper(r["type"].(string))
		}
		payload, target := r["payload"].(string), r["proxy"].(string)
		key := t + "," + payload
		if t == "MATCH" {
			key = "MATCH"
		}
		edited := false
		if nt, ok := s.topo().retarget[key]; ok {
			target, edited = nt, true
		}
		row := obj{"index": i, "text": key + "," + target, "type": t, "payload": payload, "target": target,
			"targetKind": s.targetKindOf(target), "source": r["source"], "fallback": t == "MATCH", "edited": edited, "hits": 0, "rate": 0}
		if hk := hitKeyOf(t, payload); !seen[hk] {
			seen[hk] = true
			row["hits"], row["rate"] = hits[hk], rates[hk]
		}
		out = append(out, row)
	}
	return out
}

func (s *server) topologyView(r *http.Request) any {
	q := r.URL.Query()
	all := s.topologyRules()
	kinds, perTarget := map[string]int{}, map[string]int{}
	for _, row := range all {
		kinds[row["targetKind"].(string)]++
		perTarget[row["target"].(string)]++
	}
	needle := strings.ToLower(q.Get("q"))
	var rows []obj
	for _, row := range all {
		switch {
		case needle != "" && !strings.Contains(strings.ToLower(row["text"].(string)), needle),
			q.Get("target") != "" && row["target"] != q.Get("target"),
			q.Get("kind") != "" && row["targetKind"] != q.Get("kind"),
			q.Get("hit") == "1" && row["hits"].(int) == 0,
			q.Get("edited") == "1" && !row["edited"].(bool):
			continue
		}
		rows = append(rows, row)
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit <= 0 {
		limit = 200
	}
	if limit > 500 {
		return obj{"error": obj{"code": "invalid_request", "message": "limit 最多 500"}}
	}
	total := len(rows)
	offset = min(max(offset, 0), total)
	page := rows[offset:min(total, offset+limit)]
	groups := obj{}
	for _, row := range page {
		if row["targetKind"] != "group" {
			continue
		}
		g := s.find(row["target"].(string))
		groups[g.Name] = obj{"name": g.Name, "type": g.Type, "now": g.Now, "size": len(g.All), "user": s.userGroup(g.Name) != nil,
			"rules": perTarget[g.Name]}
	}
	return obj{"revision": s.revision, "profile": s.active, "allRules": len(all), "total": total, "offset": offset, "limit": limit,
		"hitsKnown": true, "connections": len(s.conns), "kinds": kinds, "rules": page, "groups": groups}
}

func (s *server) userGroup(name string) obj {
	for _, g := range s.topo().user {
		if g["name"] == name {
			return g
		}
	}
	return nil
}

// membersView is GET /groups/{name}/members: config order, q on name or protocol, state alive|dead, paged.
func (s *server) membersView(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.find(r.PathValue("name"))
	if g == nil {
		writeErr(w, 404, "not_found", "没有这个代理组")
		return
	}
	q := r.URL.Query()
	needle, state := strings.ToLower(q.Get("q")), q.Get("state")
	items := []any{}
	for _, m := range s.groupView(g).All {
		if needle != "" && !strings.Contains(strings.ToLower(m.Name), needle) && !strings.Contains(strings.ToLower(m.Type), needle) {
			continue
		}
		if (state == "alive" && !(m.Alive && m.Delay > 0)) || (state == "dead" && m.Alive) {
			continue
		}
		items = append(items, m)
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit <= 0 {
		limit = 200
	}
	total := len(items)
	offset = min(max(offset, 0), total)
	writeJSON(w, obj{"items": items[offset:min(total, offset+limit)], "total": total, "offset": offset, "limit": limit})
}

func (s *server) topologyRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/groups/{name}/members", s.membersView)
	m.HandleFunc("GET "+prefix+"/topology", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		out := s.topologyView(r).(obj)
		s.mu.Unlock()
		if e, ok := out["error"].(obj); ok {
			writeErr(w, 400, e["code"].(string), e["message"].(string))
			return
		}
		writeJSON(w, out)
	})
	m.HandleFunc("PUT "+prefix+"/topology/rules/target", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		text, _ := b["rule"].(string)
		target, _ := b["target"].(string)
		cut := strings.LastIndex(text, ",")
		if cut < 0 {
			writeErr(w, 404, "not_found", "没有这条规则")
			return nil, false
		}
		key := text[:cut]
		found := false
		for _, row := range s.topologyRules() {
			if strings.HasPrefix(row["text"].(string), key+",") {
				found = true
			}
		}
		if !found {
			writeErr(w, 404, "not_found", "没有这条规则")
			return nil, false
		}
		if target == "" {
			delete(s.topo().retarget, key)
			return obj{"rule": text, "key": key, "target": "", "scope": s.active, "kind": "rules"}, true
		}
		if s.targetKindOf(target) == "missing" {
			writeErr(w, 400, "invalid_request", "目标不存在: "+target)
			return nil, false
		}
		s.topo().retarget[key] = target
		return obj{"rule": key + "," + target, "key": key, "target": target, "scope": s.active, "kind": "rules"}, true
	}))
	m.HandleFunc("GET "+prefix+"/node-groups", s.read(func(*http.Request) any {
		return append([]obj{}, s.topo().user...)
	}))
	m.HandleFunc("PUT "+prefix+"/node-groups/{name}", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		return s.putNodeGroup(w, r.PathValue("name"), b)
	}))
	m.HandleFunc("DELETE "+prefix+"/node-groups/{name}", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		name := r.PathValue("name")
		if s.userGroup(name) == nil {
			writeErr(w, 404, "not_found", "不是自建节点组")
			return nil, false
		}
		var refs []any
		for _, row := range s.topologyRules() {
			if row["target"] == name {
				refs = append(refs, obj{"kind": "rule", "name": row["text"]})
			}
		}
		if len(refs) > 0 {
			writeJSON409(w, obj{"error": obj{"code": "group_referenced", "message": "仍被引用", "group": name, "total": len(refs), "references": refs}})
			return nil, false
		}
		ug := s.topo().user[:0]
		for _, g := range s.topo().user {
			if g["name"] != name {
				ug = append(ug, g)
			}
		}
		s.topo().user = ug
		s.dropGroup(name)
		s.publishGroups()
		return "", true
	}))
}

func (s *server) putNodeGroup(w http.ResponseWriter, name string, b obj) (any, bool) {
	typ, _ := b["type"].(string)
	if name == "" || strings.Contains(name, ",") || len(name) > 64 {
		writeErr(w, 400, "invalid_request", "名字 1 到 64 字节, 不能有逗号")
		return nil, false
	}
	if typ != "select" && typ != "url-test" && typ != "fallback" && typ != "load-balance" {
		writeErr(w, 400, "invalid_request", "type 只能是 select / url-test / fallback / load-balance")
		return nil, false
	}
	if s.userGroup(name) == nil {
		if _, taken := s.nodes[name]; taken || s.find(name) != nil {
			writeErr(w, 422, "name_conflict", "名字已被订阅的组或节点占用")
			return nil, false
		}
	}
	raw, _ := b["proxies"].([]any)
	var proxies []string
	for _, p := range raw {
		n, _ := p.(string)
		if n == name || s.targetKindOf(n) == "missing" {
			writeErr(w, 400, "invalid_request", "成员不存在: "+n)
			return nil, false
		}
		proxies = append(proxies, n)
	}
	if len(proxies) == 0 {
		writeErr(w, 400, "invalid_request", "至少一个成员")
		return nil, false
	}
	interval := 300
	if v, ok := b["interval"].(float64); ok && v > 0 {
		interval = int(v)
	}
	g := obj{"name": name, "type": typ, "proxies": proxies, "url": "https://www.gstatic.com/generate_204", "interval": interval}
	if v, ok := b["tolerance"].(float64); ok && typ == "url-test" {
		g["tolerance"] = int(v)
	}
	if typ == "load-balance" {
		g["strategy"] = "consistent-hashing"
	}
	if old := s.userGroup(name); old != nil {
		for k := range old {
			delete(old, k)
		}
		for k, v := range g {
			old[k] = v
		}
		s.dropGroup(name)
	} else {
		s.topo().user = append(s.topo().user, g)
	}
	s.groups = append(s.groups, &group{Name: name, Type: typ, Now: proxies[0], All: proxies})
	s.publishGroups()
	return g, true
}

func (s *server) dropGroup(name string) {
	kept := s.groups[:0]
	for _, g := range s.groups {
		if g.Name != name {
			kept = append(kept, g)
		}
	}
	s.groups = kept
}
