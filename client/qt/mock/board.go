package main

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
)

// 节点看板 (CLIENT_API §3.13), faked over the mock's own groups and the consumer roster (board_usage.go): the
// daemon's board package builds, filters and pages the rows, so 7000 nodes behave as in hx-pxyd.

type boardState struct {
	tags     map[string][]string
	disabled []string
}

var mockApps = map[string][2]string{
	"firefox": {"Firefox", "firefox"}, "chrome": {"Google Chrome", "google-chrome"}, "code": {"Visual Studio Code", "vscode"},
	"telegram-desktop": {"Telegram", "telegram"}, "discord": {"Discord", "discord"}, "steam": {"Steam", "steam"},
	"spotify": {"Spotify", "spotify"}, "claude": {"Claude Code", "claude"}, "cursor": {"Cursor", "cursor"},
	"codex": {"Codex CLI", "openai"}, "node": {"MCP fetch (Node.js)", "nodedotjs"}, "hxoad": {"hxoad", ""},
}

type mockAppTable struct{}

func (mockAppTable) Lookup(_, process string) (string, string, bool) {
	app, ok := mockApps[process]
	return app[0], app[1], ok
}

func (s *server) boardInit() {
	if s.board != nil {
		return
	}
	s.board = &boardState{tags: map[string][]string{}}
	for name := range s.nodes {
		switch {
		case strings.Contains(name, "家宽"):
			s.board.tags[name] = []string{"家宽"}
		case strings.Contains(name, "01"):
			s.board.tags[name] = []string{"常用"}
		case strings.Contains(name, "IEPL") && len(name)%3 == 0:
			s.board.tags[name] = []string{"专线"}
		}
	}
}

func (s *server) boardGroupList() []groupsdelta.Group {
	groups := s.groupsView()
	if len(s.board.disabled) == 0 {
		return groups
	}
	off := map[string]bool{}
	for _, name := range s.board.disabled {
		off[name] = true
	}
	for i := range groups {
		kept := groups[i].All[:0:0]
		for _, member := range groups[i].All {
			if !off[member.Name] {
				kept = append(kept, member)
			}
		}
		groups[i].All = kept
	}
	return groups
}

func (s *server) boardRows() []board.Node {
	s.boardInit()
	nodes := board.Build(s.boardGroupList(), s.board.disabled)
	flows, _, _ := s.boardFlows()
	joins := board.Joins{Usage: map[string]usage.FlowView{}, IP: map[string]board.IP{}, Tags: s.board.tags}
	for name, flow := range flows {
		joins.Usage[name] = *flow
	}
	at := time.Now().Add(-3 * time.Hour).UTC()
	for i, node := range nodes {
		if i%9 == 0 && i < 400 {
			grade, kind, tags := "B", "datacenter", []string{"机房"}
			if i%2 == 0 {
				grade, kind, tags = "A", "residential", []string{"住宅", "原生"}
			}
			joins.IP[node.Name] = board.IP{ExitIP: "198.51.100." + strconv.Itoa(1+i%250), Type: kind, Grade: grade, Tags: tags, CheckedAt: at}
		}
	}
	return board.Join(nodes, joins)
}

func identities(consumers map[string]*usage.ConsumerView, keys ...[]string) map[string]usage.Identity {
	out := map[string]usage.Identity{}
	for _, list := range keys {
		for _, key := range list {
			if c, ok := consumers[key]; ok {
				out[key] = c.Identity
			}
		}
	}
	return out
}

func boardQueryOf(values map[string][]string) board.Query {
	get := func(k string) string {
		if v := values[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	return board.Query{Q: get("q"), Region: get("region"), Type: get("type"), State: board.State(get("state")), Tag: get("tag"),
		Group: get("group"), Consumer: get("consumer"), InUse: get("inUse") == "1" || get("inUse") == "true", Sort: get("sort")}
}

func (s *server) boardRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/board/nodes", s.read(func(r *http.Request) any {
		rows := s.boardRows()
		query := boardQueryOf(r.URL.Query())
		if r.URL.Query().Get("names") == "1" {
			names, truncated := board.Names(rows, query)
			return obj{"names": names, "truncated": truncated}
		}
		offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		page := board.Paginate(rows, query, offset, limit)
		keys := [][]string{}
		for _, node := range page.Items {
			keys = append(keys, node.Consumers, node.Recent)
		}
		_, _, consumers := s.boardFlows()
		window := r.URL.Query().Get("window")
		if window == "" {
			window = "1h"
		}
		return obj{"total": page.Total, "matched": page.Matched, "offset": page.Offset, "limit": page.Limit, "items": page.Items,
			"facets": page.Facets, "window": window, "consumers": identities(consumers, keys...)}
	}))
	m.HandleFunc("GET "+prefix+"/board/groups", s.read(func(*http.Request) any {
		s.boardInit()
		_, flows, consumers := s.boardFlows()
		groups := []obj{}
		keys := [][]string{}
		for _, g := range s.boardGroupList() {
			members := make([]usage.Member, 0, len(g.All))
			for _, m := range g.All {
				members = append(members, usage.Member{Delay: m.Delay, Alive: m.Alive})
			}
			flow := usage.FlowView{Name: g.Name, Consumers: []string{}, Recent: []string{}}
			if f := flows[g.Name]; f != nil {
				flow = *f
			}
			keys = append(keys, flow.Consumers)
			groups = append(groups, obj{"name": g.Name, "type": g.Type, "now": g.Now, "icon": g.Icon, "hidden": g.Hidden,
				"bytes": flow.Bytes, "rate": flow.Rate, "connections": flow.Connections, "spark": nonNil(flow.Spark),
				"consumers": flow.Consumers, "recent": flow.Recent, "health": usage.GroupHealth(members)})
		}
		var subscription any
		for _, p := range s.profiles {
			if p.ID == s.active {
				next := ""
				if updated, err := time.Parse(time.RFC3339, p.UpdatedAt); err == nil && p.AutoUpdateMinutes > 0 {
					next = updated.Add(time.Duration(p.AutoUpdateMinutes) * time.Minute).UTC().Format(time.RFC3339)
				}
				subscription = obj{"id": p.ID, "name": p.Name, "type": p.Type, "urlMasked": p.URLMasked, "updatedAt": p.UpdatedAt,
					"autoUpdateMinutes": p.AutoUpdateMinutes, "usage": p.Usage, "lastError": p.LastError, "nextUpdateAt": next,
					"lastChange": s.boardLastChange(p.UpdatedAt)}
			}
		}
		return obj{"window": "1h", "subscription": subscription, "groups": groups, "consumers": identities(consumers, keys...)}
	}))
	m.HandleFunc("GET "+prefix+"/usage", s.read(func(*http.Request) any {
		s.boardInit()
		nodes, groups, consumers := s.boardFlows()
		list := make([]*usage.ConsumerView, 0, len(consumers))
		series := make([]obj, 60)
		start := time.Now().Truncate(time.Minute).Add(-59 * time.Minute).UTC()
		for i := range series {
			series[i] = obj{"at": start.Add(time.Duration(i) * time.Minute).Format(time.RFC3339), "up": int64(0), "down": int64(0)}
		}
		for _, c := range consumers {
			for i, v := range c.Spark {
				series[i]["down"] = series[i]["down"].(int64) + v*9/10
				series[i]["up"] = series[i]["up"].(int64) + v/10
			}
			list = append(list, c)
		}
		sort.Slice(list, func(a, b int) bool {
			return list[a].Bytes.Up+list[a].Bytes.Down > list[b].Bytes.Up+list[b].Bytes.Down
		})
		return obj{"window": "1h", "stepSeconds": 60, "total": obj{"up": s.upTotal, "down": s.downTotal}, "series": series,
			"consumers": list, "groups": busiest(groups), "nodes": busiest(nodes)}
	}))
	m.HandleFunc("POST "+prefix+"/board/batch", s.write(func(w http.ResponseWriter, r *http.Request, body obj) (any, bool) {
		s.boardInit()
		names := []string{}
		if list, ok := body["names"].([]any); ok {
			for _, n := range list {
				if name, ok := n.(string); ok && name != "" {
					names = append(names, name)
				}
			}
		}
		if filter, ok := body["filter"].(map[string]any); ok {
			values := map[string][]string{}
			for k, v := range filter {
				switch v := v.(type) {
				case string:
					values[k] = []string{v}
				case bool:
					if v {
						values[k] = []string{"1"}
					}
				}
			}
			names, _ = board.Names(s.boardRows(), boardQueryOf(values))
		}
		if len(names) == 0 {
			writeErr(w, 400, "invalid_request", "没有选中节点")
			return nil, false
		}
		action, _ := body["action"].(string)
		tag, _ := body["tag"].(string)
		changed := 0
		switch action {
		case "tag", "untag":
			if strings.TrimSpace(tag) == "" {
				writeErr(w, 400, "invalid_request", "标签不能为空")
				return nil, false
			}
			for _, name := range names {
				tags := s.board.tags[name]
				has := containsString(tags, tag)
				if action == "tag" && !has {
					s.board.tags[name], changed = append(tags, tag), changed+1
				} else if action == "untag" && has {
					kept := []string{}
					for _, t := range tags {
						if t != tag {
							kept = append(kept, t)
						}
					}
					s.board.tags[name], changed = kept, changed+1
				}
			}
			return obj{"action": action, "changed": changed}, false
		case "disable", "enable":
			for _, name := range names {
				has := containsString(s.board.disabled, name)
				if action == "disable" && !has {
					s.board.disabled, changed = append(s.board.disabled, name), changed+1
				} else if action == "enable" && has {
					kept := []string{}
					for _, n := range s.board.disabled {
						if n != name {
							kept = append(kept, n)
						}
					}
					s.board.disabled, changed = kept, changed+1
				}
			}
			return obj{"action": action, "changed": changed, "scope": s.active, "kind": "proxies"}, changed > 0
		case "group":
			return obj{"action": action, "changed": len(names), "scope": s.active, "kind": "groups"}, true
		}
		writeErr(w, 400, "invalid_request", "未知操作")
		return nil, false
	}))
}

func nonNil(values []int64) []int64 {
	if values == nil {
		return []int64{}
	}
	return values
}

// boardLastChange is what the active subscription's last refresh did to its node list (ProfileChange): a few nodes
// in and out, as a real airport subscription moves day to day; nil for a profile never refreshed.
func (s *server) boardLastChange(updatedAt string) any {
	at, err := time.Parse(time.RFC3339, updatedAt)
	if err != nil {
		return nil
	}
	return obj{"at": at.UTC().Format(time.RFC3339), "nodes": len(s.nodes) - 2, "added": 14, "removed": 3,
		"addedNames":   []string{"🇭🇰 香港 HGC 31 | IEPL", "🇭🇰 香港 HKT 31 | IEPL", "🇯🇵 日本 东京 36 | IEPL", "🇸🇬 新加坡 DO 21 | IEPL", "🇺🇸 美国 达拉斯 25 | IEPL"},
		"removedNames": []string{"🇯🇵日本东京04", "🇹🇼 台北 ⚡ 原生", "CF-Tunnel-sjc"}}
}

// busiest lists flows the way the usage ledger does: most bytes first.
func busiest(views map[string]*usage.FlowView) []*usage.FlowView {
	out := make([]*usage.FlowView, 0, len(views))
	for _, v := range views {
		out = append(out, v)
	}
	sort.Slice(out, func(a, b int) bool {
		if x, y := out[a].Bytes.Up+out[a].Bytes.Down, out[b].Bytes.Up+out[b].Bytes.Down; x != y {
			return x > y
		}
		return out[a].Name < out[b].Name
	})
	return out
}
