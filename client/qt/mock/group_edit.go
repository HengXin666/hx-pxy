package main

import (
	"net/http"
	"sort"
	"strings"
)

// 隐藏 / 删除代理组 (CLIENT_API §3.3.1) and the traffic split (§3.4.1).

func (s *server) groupEditRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/groups/hidden", s.read(func(*http.Request) any { return s.hiddenView() }))
	m.HandleFunc("PUT "+prefix+"/groups/{name}/hidden", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		name := r.PathValue("name")
		on, _ := b["hidden"].(bool)
		if on && s.find(name) == nil {
			writeErr(w, 404, "not_found", "没有这个代理组")
			return nil, false
		}
		set := map[string]bool{}
		for _, n := range s.hidden[s.active] {
			set[n] = true
		}
		if on {
			set[name] = true
		} else {
			delete(set, name)
		}
		names := []string{}
		for n := range set {
			names = append(names, n)
		}
		sort.Strings(names)
		s.hidden[s.active] = names
		s.publish("groups", s.groupsView())
		return s.hiddenView(), true
	}))
	m.HandleFunc("DELETE "+prefix+"/groups/{name}", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		name := r.PathValue("name")
		index := -1
		for i, g := range s.groups {
			if g.Name == name && name != "GLOBAL" {
				index = i
			}
		}
		if index < 0 {
			writeErr(w, 404, "not_found", "配置里没有这个代理组")
			return nil, false
		}
		refs := []obj{}
		for _, rule := range s.rules {
			if rule["proxy"] == name {
				text := rule["type"].(string) + "," + rule["payload"].(string) + "," + name
				if rule["payload"] == "" {
					text = "MATCH," + name
				}
				refs = append(refs, obj{"kind": "rule", "name": text})
			}
		}
		for _, g := range s.groups {
			if g.Name == "GLOBAL" || g.Name == name {
				continue
			}
			for _, member := range g.All {
				if member == name {
					refs = append(refs, obj{"kind": "group", "name": g.Name})
					break
				}
			}
		}
		if len(refs) > 0 {
			total := len(refs)
			if len(refs) > 50 {
				refs = refs[:50]
			}
			writeJSON409(w, obj{"error": obj{"code": "group_referenced", "message": "group is still referenced",
				"group": name, "references": refs, "total": total}})
			return nil, false
		}
		s.groups = append(s.groups[:index], s.groups[index+1:]...)
		global := s.find("GLOBAL")
		kept := global.All[:0]
		for _, member := range global.All {
			if member != name {
				kept = append(kept, member)
			}
		}
		global.All = kept
		key := s.active + "/groups"
		layer := s.enh[key]
		if !strings.Contains(layer, "delete:") {
			layer += "delete:\n"
		}
		s.enh[key] = layer + "  - " + name + "\n"
		s.publish("groups", s.groupsView())
		return obj{"group": name, "scope": s.active, "kind": "groups"}, true
	}))
}

func writeJSON409(w http.ResponseWriter, body obj) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusConflict)
	writeJSON(w, body)
}

func (s *server) hiddenView() obj {
	names := s.hidden[s.active]
	if names == nil {
		names = []string{}
	}
	return obj{"profile": s.active, "names": names}
}

func (s *server) isHidden(name string) bool {
	for _, n := range s.hidden[s.active] {
		if n == name {
			return true
		}
	}
	return false
}

// trafficView splits the live connections by their final hop (chains[0]).
func (s *server) trafficView() obj {
	type rate struct{ up, down int64 }
	classes := map[string]*rate{"direct": {}, "proxy": {}, "reject": {}}
	type entry struct {
		node, group, class string
		up, down           int64
	}
	byNode := map[string]*entry{}
	for _, c := range s.conns {
		if c.UpSpeed == 0 && c.DownSpeed == 0 {
			continue
		}
		class := "proxy"
		hop := strings.ToUpper(c.Chains[0])
		if hop == "DIRECT" {
			class = "direct"
		} else if strings.HasPrefix(hop, "REJECT") {
			class = "reject"
		}
		classes[class].up += c.UpSpeed
		classes[class].down += c.DownSpeed
		key := c.Chains[0] + "\x00" + c.Chains[len(c.Chains)-1]
		e := byNode[key]
		if e == nil {
			e = &entry{node: c.Chains[0], group: c.Chains[len(c.Chains)-1], class: class}
			byNode[key] = e
		}
		e.up += c.UpSpeed
		e.down += c.DownSpeed
	}
	list := make([]*entry, 0, len(byNode))
	for _, e := range byNode {
		list = append(list, e)
	}
	sort.Slice(list, func(a, b int) bool { return list[a].up+list[a].down > list[b].up+list[b].down })
	top := []obj{}
	for i, e := range list {
		if i == 5 {
			break
		}
		top = append(top, obj{"node": e.node, "group": e.group, "class": e.class, "up": e.up, "down": e.down})
	}
	view := obj{"up": s.lastUp, "down": s.lastDown, "top": top}
	for k, r := range classes {
		view[k] = obj{"up": r.up, "down": r.down}
	}
	return view
}
