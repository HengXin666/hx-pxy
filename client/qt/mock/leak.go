package main

import (
	"net/http"
	"time"
)

// 泄露检测 (CLIENT_API §3.11): POST /leak-check answers a fixed, realistic result. With strict mode off it leaks
// the way a desktop with a node that cannot carry UDP does (STUN and QUIC fall to DIRECT, IPv6 skips the TUN, DNS
// upstreams dial directly); with it on everything passes but the time zone, which strict mode cannot change.
// The mock reports hx-pxy's own TUN unless -foreign-tun is set, so strict mode applies.

type leakFinding struct{ id, hop, severity, title, detail string }

func (s *server) leakRoutes(m *http.ServeMux) {
	m.HandleFunc("POST "+prefix+"/leak-check", s.write(func(http.ResponseWriter, *http.Request, obj) (any, bool) {
		return s.leakResult(), false
	}))
	m.HandleFunc("PUT "+prefix+"/strict-mode", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		ipv6, _ := b["ipv6"].(string)
		if ipv6 == "" {
			ipv6 = "block"
		}
		if ipv6 != "block" && ipv6 != "proxy" {
			writeErr(w, 400, "invalid_request", "ipv6 只能是 block 或 proxy")
			return nil, false
		}
		s.strict, _ = b["enabled"].(bool)
		s.strictIPv6 = ipv6
		return s.status(), true
	}))
}

func (s *server) strictView() obj {
	ipv6 := s.strictIPv6
	if ipv6 == "" {
		ipv6 = "block"
	}
	return obj{"enabled": s.strict, "ipv6": ipv6}
}

func (s *server) leakResult() obj {
	owner, foreign := "hx-pxy", []string{}
	if len(s.foreign) > 0 {
		owner, foreign = "foreign", s.foreign
	}
	strict := s.strict && owner == "hx-pxy"
	self := obj{"ip": "198.51.100.7", "location": "CN", "ok": true}
	proxy := obj{"ip": "203.0.113.47", "location": "US", "ok": true}
	selfV6 := obj{"ip": "2001:db8:5::23", "location": "CN", "ok": true}
	proxyUDP, resolver := self, "198.51.100.200 (CN)"
	udpChain, udpRule, udpExit := []string{"DIRECT"}, "MATCH", "198.51.100.7 (CN)"
	v6Exit, v6Iface := "2001:db8:5::23 (CN)", "wlan0"
	f := []leakFinding{
		{"tun_off", "tun", "ok", "TUN 已开", "所有程序的流量都进 TUN, 不靠程序是否认系统代理"},
		{"route_v4", "tun", "ok", "IPv4 进 TUN", "内核把公网 IPv4 发往 hx-pxy-tun"},
		{"proxy_exit", "exit", "ok", "claude.ai 出口", "203.0.113.47 (US) · DOMAIN-SUFFIX claude.ai → CLAUDE → 🇺🇸美国洛杉矶03"},
		{"match_direct", "rule", "ok", "兜底规则走代理", "MATCH,漏网之鱼"},
		{"doh_route", "dns", "ok", "加密 DNS 走代理", "浏览器 DoH 与 DoT 端点都按规则经代理或被拒"},
		{"dns_system", "dns", "ok", "系统 DNS 被劫持", "发往 192.168.1.1 的 53 端口查询进 TUN, 由 Mihomo 解析"},
		{"timezone", "app", "warn", "时区与出口地区不符", "系统时区 Asia/Shanghai (CN) · zh_CN.UTF-8, 出口在 US; 网站能从浏览器读到时区"},
		{"fingerprint", "exit", "ok", "TCP 指纹", "经代理时网站看到的 TCP/IP 指纹来自节点的系统, 不是本机 · TUN MTU 默认"},
	}
	if strict {
		proxyUDP, resolver = obj{"ip": "", "location": "", "ok": false, "error": "被严格模式拒绝"}, "203.0.113.53 (US)"
		udpChain, udpRule, udpExit = []string{"REJECT"}, "NETWORK UDP", "拒绝 (回落 TCP)"
		v6Exit, v6Iface = "拒绝", "hx-pxy-tun"
		v6Text := "严格模式: IPv6 一律拒绝"
		if s.strictIPv6 == "proxy" {
			v6Exit, v6Text = "2001:db8:77::9 (US)", "严格模式: IPv6 照规则走节点"
		}
		f = append(f,
			leakFinding{"udp_fallback_direct", "rule", "ok", "UDP 兜底拒绝", "严格模式: 节点不支持 UDP 时拒绝, 不落直连"},
			leakFinding{"proxy_udp", "node", "ok", "UDP 被拒绝", "严格模式拒绝了节点带不了的 UDP: WebRTC 没有 UDP 候选, QUIC 回落 TCP; 节点 🇺🇸美国洛杉矶03 不支持 UDP"},
			leakFinding{"udp_exit", "exit", "ok", "UDP 不直连", "STUN 被拒绝, 网页拿不到真实地址"},
			leakFinding{"ipv6_bypass", "tun", "ok", "IPv6 进 TUN", v6Text},
			leakFinding{"route_v6", "tun", "ok", "IPv6 进 TUN", "内核把公网 IPv6 发往 hx-pxy-tun"},
			leakFinding{"dns_upstream_direct", "dns", "ok", "DNS 上游按规则出站", "respect-rules 开"},
			leakFinding{"dns_tcp_unhijacked", "dns", "ok", "DNS 全劫持", "UDP 与 TCP 53 都劫持"},
			leakFinding{"dns_resolver", "dns", "ok", "DNS 解析器", "上游解析器以 203.0.113.53 (US) 对外查询, 与出口同地区"},
			leakFinding{"process_udp_direct", "app", "ok", "每进程路径", "5 个程序, 没有 UDP 落到兜底直连"},
		)
	} else {
		f = append(f,
			leakFinding{"udp_fallback_direct", "rule", "leak", "UDP 会落到直连", "命中规则的节点不支持 UDP 时 Mihomo 跳过该规则, 最后落到内置 DIRECT"},
			leakFinding{"proxy_udp", "node", "leak", "UDP 落到直连", "STUN 经规则后走了 DIRECT, 对方看到 198.51.100.7; 节点 🇺🇸美国洛杉矶03 不支持 UDP; WebRTC 与 QUIC 会露出真实 IP; 打开严格模式改为拒绝, 或换支持 UDP 的节点"},
			leakFinding{"udp_exit", "exit", "leak", "WebRTC 会露出真实 IP", "STUN 看到 198.51.100.7 (CN), 与 TCP 出口 203.0.113.47 (US) 不同"},
			leakFinding{"ipv6_bypass", "tun", "leak", "IPv6 绕过 TUN", "TUN 没有 inet6 地址且 strict-route 关, 主机的 IPv6 走 wlan0 直连"},
			leakFinding{"route_v6", "tun", "leak", "IPv6 绕过 TUN", "内核把公网 IPv6 发往 wlan0 (2001:db8:5::23)"},
			leakFinding{"dns_upstream_direct", "dns", "warn", "DNS 上游直连", "nameserver 223.5.5.5, 119.29.29.29 不按规则出站, 解析器看到真实 IP"},
			leakFinding{"dns_tcp_unhijacked", "dns", "warn", "TCP 53 未劫持", "dns-hijack 只有 any:53, 走 TCP 的 DNS 查询不进 Mihomo"},
			leakFinding{"dns_resolver", "dns", "leak", "DNS 解析器", "上游解析器以 198.51.100.200 (CN) 对外查询, 与出口 US 不同"},
			leakFinding{"process_udp_direct", "app", "leak", "有程序的 UDP 落到直连", "chrome 3 条, discord 2 条 UDP 走了兜底 DIRECT"},
		)
	}
	worst := map[string]string{}
	rank := map[string]int{"ok": 0, "warn": 1, "leak": 2}
	leaking := false
	findings := make([]obj, 0, len(f))
	for _, x := range f {
		hop := x.hop
		if hop == "dns" {
			hop = "rule"
		}
		if rank[x.severity] > rank[worst[hop]] {
			worst[hop] = x.severity
		}
		leaking = leaking || x.severity == "leak"
		findings = append(findings, obj{"id": x.id, "hop": x.hop, "severity": x.severity, "title": x.title, "detail": x.detail})
	}
	sev := func(hop string) string {
		if w := worst[hop]; w != "" {
			return w
		}
		return "ok"
	}
	path := []obj{
		{"hop": "app", "label": "chrome", "severity": sev("app")},
		{"hop": "tun", "label": "hx-pxy TUN", "severity": sev("tun")},
		{"hop": "rule", "label": "DOMAIN-SUFFIX claude.ai", "severity": sev("rule")},
		{"hop": "group", "label": "CLAUDE", "severity": sev("group")},
		{"hop": "node", "label": "🇺🇸美国洛杉矶03", "severity": sev("node")},
		{"hop": "exit", "label": "203.0.113.47 (US)", "severity": sev("exit")},
	}
	rowSev := func(ids ...string) (string, string) {
		severity, detail := "ok", ""
		for _, id := range ids {
			for _, x := range f {
				if x.id == id && (detail == "" || rank[x.severity] > rank[severity]) {
					severity, detail = x.severity, x.title+": "+x.detail
				}
			}
		}
		return severity, detail
	}
	row := func(id, name, rule string, chain []string, nodeUDP any, exit string, ids ...string) obj {
		severity, detail := rowSev(ids...)
		r := obj{"id": id, "name": name, "rule": rule, "chain": chain, "exit": exit, "severity": severity, "detail": detail}
		if nodeUDP != nil {
			r["nodeUdp"] = nodeUDP
		}
		return r
	}
	udp := row("udp", "UDP (WebRTC, STUN)", udpRule, udpChain, false, udpExit, "proxy_udp", "udp_exit", "udp_fallback_direct", "process_udp_direct")
	quic := obj{"id": "quic", "name": "QUIC (HTTP/3)", "rule": udpRule, "chain": udpChain, "exit": udpExit, "nodeUdp": false,
		"severity": udp["severity"], "detail": "QUIC 是 UDP 443, 与上一行同路: " + udp["detail"].(string)}
	if strict {
		quic["severity"], quic["detail"] = "ok", "UDP 443 被拒, 浏览器回落 HTTP/2 经 TCP 代理"
	}
	protocols := []obj{
		row("tcp", "TCP (网页, API)", "DOMAIN-SUFFIX claude.ai", []string{"CLAUDE", "🇺🇸美国洛杉矶03"}, false, "203.0.113.47 (US)", "proxy_exit", "route_v4"),
		udp, quic,
		row("dns", "DNS (明文 53)", "dns-hijack", []string{}, nil, resolver, "dns_system", "dns_resolver", "dns_upstream_direct", "dns_tcp_unhijacked"),
		row("doh", "DoH / DoT", "DOMAIN dns.google", []string{"漏网之鱼", "良心云", "🇺🇸美国洛杉矶03"}, nil, "🇺🇸美国洛杉矶03", "doh_route"),
		row("ipv6", "IPv6", "", []string{}, nil, v6Exit, "route_v6", "ipv6_bypass"),
	}
	direct, fallback := 9, 5
	if strict {
		direct, fallback = 4, 0
	}
	return obj{"leaking": leaking, "tunOwner": owner, "foreignTun": foreign, "strictMode": s.strictView(), "strictActive": strict,
		"path": path, "findings": findings, "protocols": protocols,
		"exits": obj{"self": self, "selfIpv6": selfV6, "selfUdp": self, "proxy": proxy, "proxyUdp": proxyUDP, "dnsResolver": resolver},
		"routes": []obj{{"target": "1.1.1.1:53", "source": "198.18.0.1", "interface": "hx-pxy-tun"},
			{"target": "[2606:4700:4700::1111]:53", "source": "2001:db8:5::23", "interface": v6Iface}},
		"locale": obj{"timeZone": "Asia/Shanghai", "country": "CN", "language": "zh_CN.UTF-8"},
		"processes": []obj{
			{"process": "chrome", "connections": 42, "direct": direct, "udpFallback": fallback * 3 / 5},
			{"process": "discord", "connections": 11, "direct": 2, "udpFallback": fallback * 2 / 5},
			{"process": "code", "connections": 8, "direct": 1, "udpFallback": 0},
			{"process": "telegram-desktop", "connections": 5, "direct": 0, "udpFallback": 0},
			{"process": "curl", "connections": 1, "direct": 0, "udpFallback": 0},
		},
		"checkedAt": time.Now().UTC().Format(time.RFC3339)}
}
