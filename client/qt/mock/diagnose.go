package main

import (
	"math/rand"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Closing connections on a switch and the staged diagnosis (CLIENT_API §3.1, §3.7), faked: same shapes, a verdict
// that follows the selected node's state.

func (s *server) diagnoseRoutes(m *http.ServeMux) {
	// {"mode": smart|all|off} (#261) or the older {"enabled"}: true keeps smart / all, turning on from off is smart
	m.HandleFunc("PUT "+prefix+"/close-on-switch", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		mode, _ := b["mode"].(string)
		if on, ok := b["enabled"].(bool); ok && mode == "" {
			mode = "off"
			if on {
				mode = s.switchCloseMode()
				if mode == "off" {
					mode = "smart"
				}
			}
		}
		if mode != "smart" && mode != "all" && mode != "off" {
			writeErr(w, 400, "invalid_request", "mode must be smart, all or off")
			return nil, false
		}
		s.switchClose = mode
		s.keepOnSwitch = mode == "off"
		return s.status(), true
	}))
	m.HandleFunc("PUT "+prefix+"/block-pcdn", s.write(func(_ http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		on, _ := b["enabled"].(bool)
		s.allowPCDN = !on
		return s.status(), true
	}))
	m.HandleFunc("PUT "+prefix+"/role", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		role, _ := b["role"].(string)
		confirm, _ := b["confirm"].(bool)
		switch {
		case role != "service" && role != "desktop":
			writeErr(w, 400, "invalid_request", "role must be service or desktop")
			return nil, false
		case role == "desktop" && s.service && !confirm:
			writeErr(w, 409, "confirmation_required", "send confirm: true")
			return nil, false
		}
		s.service = role == "service"
		return s.status(), true
	}))
	m.HandleFunc("POST "+prefix+"/diagnose", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		if !s.diag.TryLock() {
			writeErr(w, 409, "diagnose_busy", "another diagnosis is running")
			return nil, false
		}
		defer s.diag.Unlock()
		raw, _ := b["url"].(string)
		if strings.TrimSpace(raw) == "" {
			raw = "https://www.google.com"
		}
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		parsed, err := url.Parse(raw)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
			writeErr(w, 400, "invalid_request", "url must be http or https")
			return nil, false
		}
		// the real daemon takes a few seconds; the lock is held, so keep the pause short
		time.Sleep(600 * time.Millisecond)
		return s.fakeDiagnosis(parsed), false
	}))
}

// closeVia drops the connections whose chain passes through name.
func (s *server) closeVia(name string) {
	kept := s.conns[:0]
	for _, c := range s.conns {
		if !slices.Contains(c.Chains, name) {
			kept = append(kept, c)
		}
	}
	s.conns = kept
}

func (s *server) fakeDiagnosis(target *url.URL) obj {
	group := s.groups[0]
	n := s.resolve(group.Name)
	jitter := func(base int) int { return base + rand.Intn(base/2+1) }
	stage := func(name string, ms int, ok bool, detail string) obj {
		return obj{"name": name, "ms": ms, "ok": ok, "detail": detail}
	}
	node204, nodeTarget := jitter(180), jitter(260)
	verdict, summary := "ok", "各段都正常: 本机, DNS, 节点与目标都没有明显变慢"
	if !n.Alive {
		node204, nodeTarget = 0, 0
		verdict, summary = "node_down", "节点 "+n.Name+" 连 generate_204 都超时, 节点不可用; 换一个节点"
	} else if n.Delay > 300 {
		node204 = 1200 + n.Delay
		verdict, summary = "node_slow", "节点 "+n.Name+" 测 generate_204 太慢, 节点本身慢; 换一个节点"
	}
	stages := []obj{
		stage("controller", 1, true, "Mihomo v1.19.29 · 512 条连接"),
		stage("dns", jitter(14), true, "142.250.72.196, 2607:f8b0:4007:80d::2004"),
		stage("local", 1, true, "127.0.0.1:7897"),
		stage("connect", 1, true, "本机监听器应答 CONNECT"),
		stage("tls", jitter(320), n.Alive, "规则匹配 + 连节点 + 节点连目标 + TLS 握手"),
		stage("first_byte", jitter(150), n.Alive, "发出请求到收到第一个字节"),
		stage("request", jitter(520), n.Alive, "HTTP 200 · 读了 65536 字节"),
		stage("node_204", node204, node204 > 0, n.Name+" → https://www.gstatic.com/generate_204"),
		stage("node_target", nodeTarget, nodeTarget > 0, n.Name+" → "+target.String()),
		stage("direct", 0, false, "DIRECT → "+target.String()+": 超时或失败"),
	}
	status := 200
	if !n.Alive {
		status = 0
	}
	return obj{"url": target.String(), "host": target.Hostname(), "status": status, "rule": "MATCH", "rulePayload": "",
		"chains": []string{n.Name, group.Name}, "node": n.Name, "stages": stages, "verdict": verdict, "summary": summary}
}

func (s *server) switchCloseMode() string {
	if s.switchClose == "" {
		return "smart"
	}
	return s.switchClose
}
