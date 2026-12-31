package main

import (
	"hash/fnv"
	"math"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
)

// Who uses the mock's nodes (节点看板, GET /usage): a fixed roster of desktop apps, Agents through the unified
// entry (MCP clients) and the fastest-node exit, proxy services other people reach through hx-pxy's listeners, and
// a phone on the LAN, each with the groups it goes through. Some also go through hx-pxyd's own 出口组 (pool.go), so
// the 出口组 and 节点池 pages show their 使用者, among them webx services and a container named from their systemd
// unit. Identities come from the real usage.Identify; the numbers are deterministic per consumer with a slow live
// wobble, so shots are stable and the page still moves.

type mockConsumer struct {
	process, inbound, user, source string
	label                          string // a proxy service's name (hx-pxyd names listeners from its own records)
	groups                         []string
	server                         []string    // hx-pxyd's own 出口组 it goes through
	owner                          usage.Owner // who holds the socket, as procunit reads it
	nodes                          int         // nodes per group it spreads over
	mbps                           float64     // live download rate, MB/s
	recent                         bool        // used earlier in the window, idle now
}

var roster = []mockConsumer{
	{process: "firefox", groups: []string{"良心云", "🎥 Netflix", "📹 YouTube"}, nodes: 2, mbps: 3.2},
	{process: "chrome", groups: []string{"自动选择", "📹 YouTube", "🤖 OpenAI"}, nodes: 2, mbps: 2.1},
	{process: "claude", inbound: "hxe-hub", groups: []string{"CLAUDE", "🤖 OpenAI"}, nodes: 1, mbps: 0.4},
	{process: "cursor", inbound: "hxe-hub", groups: []string{"CLAUDE", "🤖 OpenAI"}, nodes: 2, mbps: 0.3},
	{process: "codex", inbound: "hxe-hub", groups: []string{"🤖 OpenAI"}, nodes: 1, mbps: 0.2},
	{process: "node", inbound: "hxe-hub", groups: []string{"自动选择"}, nodes: 3, mbps: 0.1},
	{process: "hxoad", inbound: "hx-fastest", groups: []string{"hx-probe"}, nodes: 24, mbps: 0.6},
	{process: "hx-pxyd", inbound: "hx-fastest", groups: []string{"hx-probe", "🇭🇰 香港节点"}, nodes: 18, mbps: 0.3},
	{inbound: "hx-in-residential", user: "alice", label: "家宽出口服务 · alice", groups: []string{"🏠 家宽出口"}, nodes: 3, mbps: 1.4},
	{inbound: "hx-in-relay", user: "bob", label: "中转服务 · bob", groups: []string{"🇯🇵 日本节点", "🇭🇰 香港节点"}, server: []string{"亚洲自动"}, nodes: 4, mbps: 0.9},
	{process: "telegram-desktop", groups: []string{"📲 Telegram"}, nodes: 2, mbps: 0.5},
	{process: "code", groups: []string{"良心云", "CLAUDE"}, nodes: 1, mbps: 0.2},
	{process: "steam", groups: []string{"自动选择", "🇯🇵 日本节点"}, nodes: 3, mbps: 4.8},
	{process: "discord", groups: []string{"🇯🇵 日本节点"}, nodes: 1, mbps: 0.3},
	{process: "spotify", groups: []string{"🇸🇬 狮城节点"}, nodes: 1, mbps: 0.4, recent: true},
	{source: "192.168.1.42:51234", inbound: "DEFAULT-MIXED", groups: []string{"🇺🇸 美国节点", "WorkBuddy"}, nodes: 2, mbps: 0.7},
	{process: "go", groups: []string{"良心云"}, nodes: 1, mbps: 0.1, recent: true},
	{process: "python3", server: []string{"美国落地", "亚洲自动"}, nodes: 2, mbps: 1.1,
		owner: usage.Owner{PID: 4242, Process: "python3", Service: "hark2api", Unit: "hx-app-svc-hark2api-1a2b3c.service", Raw: "hx-app-svc-hark2api-1a2b3c.service"}},
	{process: "node", server: []string{"美国落地"}, nodes: 1, mbps: 0.6,
		owner: usage.Owner{PID: 5120, Process: "node", Service: "botark", Unit: "hx-app-svc-botark.service", Raw: "hx-app-svc-botark.service"}},
	{process: "curl", server: []string{"亚洲自动"}, nodes: 2, mbps: 0.2,
		owner: usage.Owner{PID: 7781, Process: "curl", Container: "3f2a9c1b7d4e", Unit: "docker-3f2a9c1b7d4e.scope", Raw: "docker-3f2a9c1b7d4e5f60718293a4b5c6d7e8f9a0b1c2d3e4f5a6b7c8d9e0f1a2b3c4.scope"}},
	{process: "python3", server: []string{"兜底"}, nodes: 1, mbps: 0.1, recent: true,
		owner: usage.Owner{PID: 3310, Process: "python3", Unit: "ollama-sync.service", Raw: "ollama-sync.service"}},
}

// serverPaths: the pool nodes (pool.go, by index) each 出口组 of the mock picks from.
var serverPaths = map[string][]int{"亚洲自动": {0, 1, 2, 3}, "美国落地": {4, 5}, "兜底": {0, 4}}

// serverHops follows one of hx-pxyd's own 出口组 to `n` pool nodes, named as Mihomo has them (hx-node-<fingerprint>).
func (s *server) serverHops(groupName string, seed uint32, n int) [][]string {
	s.pool.mu.Lock()
	defer s.pool.mu.Unlock()
	picks := serverPaths[groupName]
	out := [][]string{}
	for i := 0; i < n && i < len(picks); i++ {
		node := s.pool.nodes[picks[(int(seed%997)+i)%len(picks)]]
		out = append(out, []string{groupName, memberName(node)})
	}
	return out
}

func hash32(parts ...string) uint32 {
	h := fnv.New32a()
	for _, p := range parts {
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
	}
	return h.Sum32()
}

// spark is 60 one-minute byte counts around rate (bytes/s), shaped per seed.
func spark(seed uint32, rate float64) []int64 {
	out := make([]int64, 60)
	phase := float64(seed%628) / 100
	for i := range out {
		wave := 0.65 + 0.35*math.Sin(float64(i)/6+phase) + 0.2*math.Sin(float64(i)/2.3+phase*2)
		if (uint32(i)*2654435761+seed)%17 == 0 {
			wave += 0.9 // a burst: a download, a page full of video
		}
		out[i] = int64(math.Max(0.05, wave) * rate * 60)
	}
	return out
}

// hops follows a group to `n` real nodes: members spread by the consumer's seed, sub-groups through their choice.
func (s *server) hops(groupName string, seed uint32, n int) [][]string {
	g := s.find(groupName)
	if g == nil || len(g.All) == 0 {
		return nil
	}
	out := [][]string{}
	seen := map[string]bool{}
	for i := 0; len(out) < n && i < n*4; i++ {
		member := g.All[int((seed+uint32(i)*2246822519)%uint32(len(g.All)))]
		path := []string{groupName}
		for depth := 0; depth < 4; depth++ {
			sub := s.find(member)
			if sub == nil {
				break
			}
			path = append(path, member)
			member = sub.Now
		}
		nd, ok := s.nodes[member]
		if !ok || !nd.Alive || seen[member] || member == "DIRECT" {
			continue
		}
		seen[member] = true
		out = append(out, append(path, member))
	}
	return out
}

// boardFlows folds the roster into nodes, groups and consumers, the shapes the usage ledger hands the board.
func (s *server) boardFlows() (nodes, groups map[string]*usage.FlowView, consumers map[string]*usage.ConsumerView) {
	nodes, groups, consumers = map[string]*usage.FlowView{}, map[string]*usage.FlowView{}, map[string]*usage.ConsumerView{}
	tick := float64(time.Now().Unix()) / 9
	add := func(views map[string]*usage.FlowView, name, key string, live bool, bytes, rate usage.Counter, conns int, sp []int64) {
		view := views[name]
		if view == nil {
			view = &usage.FlowView{Name: name, Consumers: []string{}, Recent: []string{}}
			view.Spark = make([]int64, 60)
			views[name] = view
		}
		view.Bytes.Up, view.Bytes.Down = view.Bytes.Up+bytes.Up, view.Bytes.Down+bytes.Down
		view.Rate.Up, view.Rate.Down = view.Rate.Up+rate.Up, view.Rate.Down+rate.Down
		view.Connections += conns
		for i := range sp {
			view.Spark[i] += sp[i]
		}
		if live && !containsString(view.Consumers, key) {
			view.Consumers = append(view.Consumers, key)
		}
		if !containsString(view.Recent, key) {
			view.Recent = append(view.Recent, key)
		}
	}
	for k, c := range roster {
		id := usage.Identify(usage.Flow{Process: c.process, Inbound: c.inbound, InboundUser: c.user, Source: c.source, Owner: c.owner}, mockAppTable{})
		if c.label != "" {
			id.Label = c.label
		}
		seed := hash32(id.Key)
		consumer := &usage.ConsumerView{Identity: id, Groups: []string{}, Nodes: []string{}, Chains: []usage.Chain{}}
		consumer.Spark = make([]int64, 60)
		through := append(append([]string{}, c.groups...), c.server...)
		for g, groupName := range through {
			paths := s.hops(groupName, seed+hash32(groupName), c.nodes)
			if g >= len(c.groups) {
				paths = s.serverHops(groupName, seed+hash32(groupName), c.nodes)
			}
			for j, path := range paths {
				share := 1 / float64(len(through)*len(paths)) * (1 + 0.3*float64(j%2))
				down := c.mbps * 1e6 * share * (0.75 + 0.25*math.Sin(tick+float64(k)))
				rate := usage.Counter{Up: int64(down / 9), Down: int64(down)}
				conns := 1 + int((seed>>uint(j%16))%9)
				if c.recent {
					rate, conns = usage.Counter{}, 0
				}
				sp := spark(seed+uint32(j), c.mbps*1e6*share)
				var total int64
				for _, v := range sp {
					total += v
				}
				bytes := usage.Counter{Up: total / 9, Down: total}
				node := path[len(path)-1]
				add(nodes, node, id.Key, !c.recent, bytes, rate, conns, sp)
				add(groups, groupName, id.Key, !c.recent, bytes, rate, conns, sp)
				consumer.Bytes.Up, consumer.Bytes.Down = consumer.Bytes.Up+bytes.Up, consumer.Bytes.Down+bytes.Down
				consumer.Rate.Up, consumer.Rate.Down = consumer.Rate.Up+rate.Up, consumer.Rate.Down+rate.Down
				consumer.Connections += conns
				for i := range sp {
					consumer.Spark[i] += sp[i]
				}
				if !containsString(consumer.Groups, groupName) {
					consumer.Groups = append(consumer.Groups, groupName)
				}
				if !containsString(consumer.Nodes, node) && len(consumer.Nodes) < 8 {
					consumer.Nodes = append(consumer.Nodes, node)
				}
				if !c.recent && len(consumer.Chains) < 8 {
					consumer.Chains = append(consumer.Chains, usage.Chain{Hops: path, Rule: "RULE-SET", Connections: conns})
				}
			}
		}
		if len(consumer.Groups) > 0 {
			consumers[id.Key] = consumer
		}
	}
	return nodes, groups, consumers
}

func containsString(values []string, value string) bool {
	for _, v := range values {
		if v == value {
			return true
		}
	}
	return false
}
