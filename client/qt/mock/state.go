package main

import (
	"encoding/json"
	"fmt"
	mrand "math/rand"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
)

// ---- events ----

func (s *server) publish(event string, data any) {
	b, _ := json.Marshal(data)
	topic := event
	if event == "log" {
		topic = "logs"
	}
	for ch, topics := range s.subs {
		if topics[topic] {
			select {
			case ch <- [2]string{event, string(b)}:
			default: // slow subscriber: drop, like a bounded queue
			}
		}
	}
}

func (s *server) bump() { s.revision++; s.publish("state", s.status()) }

func (s *server) tick() {
	t := time.NewTicker(time.Second)
	logT := time.NewTicker(350 * time.Millisecond)
	for {
		select {
		case <-logT.C:
			s.mu.Lock()
			s.publish("log", s.fakeLog())
			s.mu.Unlock()
		case <-t.C:
			s.mu.Lock()
			var up, down int64
			kept := s.conns[:0]
			for _, c := range s.conns {
				if mrand.Intn(100) < 3 {
					continue
				}
				if mrand.Intn(3) == 0 {
					c.UpSpeed = int64(mrand.ExpFloat64() * 2000)
					c.DownSpeed = int64(mrand.ExpFloat64() * 9000)
				} else {
					c.UpSpeed, c.DownSpeed = c.UpSpeed/2, c.DownSpeed/2
				}
				c.Upload += c.UpSpeed
				c.Download += c.DownSpeed
				up, down = up+c.UpSpeed, down+c.DownSpeed
				kept = append(kept, c)
			}
			s.conns = kept
			for missing := s.target - len(s.conns); missing > 0; missing-- {
				s.conns = append(s.conns, s.newConn())
			}
			s.upTotal, s.downTotal = s.upTotal+up, s.downTotal+down
			s.lastUp, s.lastDown = up, down
			s.publish("traffic", s.trafficView())
			s.publish("connections", s.connections())
			s.mu.Unlock()
		}
	}
}

func (s *server) fakeLog() obj {
	lv := []string{"info", "info", "info", "debug", "warning", "error"}[mrand.Intn(6)]
	c := s.conns[mrand.Intn(len(s.conns))]
	msg := fmt.Sprintf("[TCP] 127.0.0.1:%d(%s) --> %s match %s(%s) using %s", 30000+mrand.Intn(30000), c.Process, c.Host, c.Rule, c.RulePayload, strings.Join(c.Chains, "/"))
	src := "dataplane"
	switch lv {
	case "warning":
		msg = fmt.Sprintf("[TCP] dial %s (match %s) error: i/o timeout", c.Host, c.Rule)
	case "error":
		msg, src = "profile WorkBuddy: 刷新失败: 502 Bad Gateway, 保留上一份", "control"
	}
	return obj{"time": time.Now().UTC().Format(time.RFC3339Nano), "level": lv, "source": src, "message": msg}
}

// ---- views ----

func (s *server) status() obj {
	reason := s.tunReason
	if len(s.foreign) > 0 {
		reason = "foreign_tun"
	}
	foreign := s.foreign
	if foreign == nil {
		foreign = []string{}
	}
	// R13 facts: the mock's data plane always runs, so a switched-on TUN is
	// active unless a foreign TUN made the compiler withhold it.
	tunActive, activeReason := s.tun && reason == "", ""
	if s.tun && !tunActive {
		activeReason = "withheld"
	}
	return obj{"revision": s.revision, "mode": s.mode,
		"tun":           obj{"enabled": s.tun, "available": reason == "", "reason": reason, "bypassReason": "", "active": tunActive, "activeReason": activeReason},
		"systemProxy":   obj{"enabled": s.sysProxy, "applied": s.sysProxy, "desktop": "kde", "bypass": []string{"localhost", "127.0.0.0/8", "::1"}},
		"ports":         obj{"mixed": 7897, "socks": 0, "http": 0, "probe": 41871, "sharedInbound": 7890, "entry": 7880},
		"activeProfile": s.active, "dataplane": obj{"running": true, "version": "v1.19.29", "lastApplyError": ""}, "foreignTun": foreign,
		"closeOnSwitch": !s.keepOnSwitch, "switchClose": s.switchCloseMode(), "blockPCDN": !s.allowPCDN, "role": s.roleView(), "strictMode": s.strictView()}
}

// roleView is /status.role (CLIENT_API §3.1).
func (s *server) roleView() obj {
	if !s.service {
		return obj{"current": "desktop", "reason": "user", "summary": "桌面代理: hx-pxy 接管本机上网 (TUN / 系统代理按开关)", "takeover": []string{}}
	}
	takeover := []string{"verge_gui", "verge_core", "verge_autostart"}
	if s.tun {
		takeover = append(takeover, "tun")
	}
	if s.sysProxy {
		takeover = append(takeover, "system_proxy")
	}
	return obj{"current": "service", "reason": "verge_detected",
		"summary": "服务: 只跑 hx-pxy 自己的监听器, 代理服务和 Agent 接口; 不开 TUN, 不改系统代理和 DNS, 不碰 Clash Verge", "takeover": takeover}
}

func (s *server) groupView(g *group) groupsdelta.Group {
	all := make([]groupsdelta.GroupMember, 0, len(g.All))
	for _, n := range g.All {
		if nd, ok := s.nodes[n]; ok {
			origin := "proxy"
			if nd.Type == "direct" || nd.Type == "reject" {
				origin = "builtin"
			}
			all = append(all, groupsdelta.GroupMember{Name: nd.Name, Type: nd.Type, UDP: nd.UDP, Delay: nd.Delay, Alive: nd.Alive,
				Origin: origin, Region: board.RegionOf(nd.Name), Placeholder: strings.Contains(nd.Name, "剩余流量")})
		} else { // a group used as a member
			d := s.resolve(n)
			all = append(all, groupsdelta.GroupMember{Name: n, Type: "group", UDP: true, Delay: d.Delay, Alive: d.Alive, Origin: "group"})
		}
	}
	return groupsdelta.Group{Name: g.Name, Type: g.Type, Now: g.Now, Hidden: g.Hidden, UserHidden: s.isHidden(g.Name), Icon: g.Icon, All: all}
}

func (s *server) groupsView() []groupsdelta.Group {
	out := make([]groupsdelta.Group, 0, len(s.groups))
	for _, g := range s.groups {
		out = append(out, s.groupView(g))
	}
	return out
}

// deltaStream is what one groups.delta subscriber was sent last (CLIENT_API §4).
type deltaStream struct {
	version uint64
	last    []groupsdelta.Group
}

// publishGroups pushes the groups like hx-pxyd: the whole list on `groups`, only the change on groups.delta
// (internal/clientprofile/groupsdelta, the diff hx-pxyd uses).
func (s *server) publishGroups() {
	groups := s.groupsView()
	s.publish("groups", groups)
	for ch, stream := range s.deltas {
		changes, order := groupsdelta.Diff(stream.last, groups)
		if len(changes) == 0 && order == nil {
			continue
		}
		delta := groupsdelta.Delta{From: stream.version, Version: stream.version + 1, Order: order, Changes: changes}
		b, _ := json.Marshal(delta)
		select {
		case ch <- [2]string{"groups.delta", string(b)}:
			stream.version, stream.last = delta.Version, groups
		default: // slow subscriber: the version gap makes the client resubscribe
			stream.version++
		}
	}
}

// resolve follows a group's selection down to a real node.
func (s *server) resolve(name string) *node {
	for i := 0; i < 8; i++ {
		if n, ok := s.nodes[name]; ok {
			return n
		}
		g := s.find(name)
		if g == nil {
			break
		}
		name = g.Now
	}
	return &node{}
}

func (s *server) find(name string) *group {
	for _, g := range s.groups {
		if g.Name == name {
			return g
		}
	}
	return nil
}

func (s *server) connections() obj {
	return obj{"uploadTotal": s.upTotal, "downloadTotal": s.downTotal, "items": s.conns}
}

func (s *server) profilesView() obj { return obj{"active": s.active, "items": s.profiles} }

func (s *server) profileByID(id string) *profile {
	for _, p := range s.profiles {
		if p.ID == id {
			return p
		}
	}
	return nil
}
