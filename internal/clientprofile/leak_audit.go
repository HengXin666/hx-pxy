package clientprofile

import (
	"fmt"
	"strings"
)

// The static half of the leak check (POST /leak-check, CLIENT_API §3.9):
// what the active document and the client switches let leave without the
// proxy, read without touching the network. The live half is leak_check.go.

// Hops of the path app → TUN → rule → group → node → exit that a finding is
// pinned on, plus dns for the resolver path beside it.
const (
	LeakHopApp   = "app"
	LeakHopTUN   = "tun"
	LeakHopRule  = "rule"
	LeakHopGroup = "group"
	LeakHopNode  = "node"
	LeakHopExit  = "exit"
	LeakHopDNS   = "dns"
)

// Finding severities: ok (checked, no leak), warn (a weaker signal or one
// that depends on the network) and leak.
const (
	LeakOK   = "ok"
	LeakWarn = "warn"
	LeakLeak = "leak"
)

// Static finding IDs; the live ones are in leak_check.go.
const (
	LeakTUNOff            = "tun_off"
	LeakUDPFallbackDirect = "udp_fallback_direct"
	LeakIPv6Bypass        = "ipv6_bypass"
	LeakDNSUpstreamDirect = "dns_upstream_direct"
	LeakDNSTCPUnhijacked  = "dns_tcp_unhijacked"
	LeakMatchDirect       = "match_direct"
)

// LeakFinding is one check. ID and Severity are the stable contract; Title
// and Detail are for people.
type LeakFinding struct {
	ID       string `json:"id"`
	Hop      string `json:"hop"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

// udpNativeTypes are proxy types Mihomo carries UDP over without `udp: true`.
var udpNativeTypes = map[string]struct{}{
	"hysteria": {}, "hysteria2": {}, "tuic": {}, "wireguard": {}, "direct": {},
}

// auditLeaks reads the composed document (before the compiler's merge) and
// the switches. Every check yields a finding, ok included, in a fixed order.
/*
泄露检测: 静态审计 + 经 hx-diag 入口实测, 严格模式开关
.agents/notes/implemented/feature/2026-12-29-client-leak-check-strict-mode.md
*/
func auditLeaks(document Document) []LeakFinding {
	strict := document.Strict.Active(document.TUN)
	config := document.Config
	if config == nil {
		config = map[string]any{}
	}
	tun, _ := config["tun"].(map[string]any)
	dns, _ := config["dns"].(map[string]any)
	findings := make([]LeakFinding, 0, 6)
	add := func(id, hop, severity, title, detail string) {
		findings = append(findings, LeakFinding{ID: id, Hop: hop, Severity: severity, Title: title, Detail: detail})
	}

	if document.TUN {
		add(LeakTUNOff, LeakHopTUN, LeakOK, "TUN 已开", "所有程序的流量都进 TUN, 不靠程序是否认系统代理")
	} else {
		add(LeakTUNOff, LeakHopTUN, LeakWarn, "TUN 未开",
			"只有认系统代理的程序走代理; 浏览器的 WebRTC, 命令行工具和自带网络栈的程序直连")
	}

	noUDP, total := proxiesWithoutUDP(config["proxies"])
	switch {
	case !document.TUN:
		add(LeakUDPFallbackDirect, LeakHopRule, LeakOK, "UDP 兜底", "TUN 未开, 不经规则")
	case strict:
		add(LeakUDPFallbackDirect, LeakHopRule, LeakOK, "UDP 兜底拒绝", "严格模式: 节点不支持 UDP 时拒绝, 不落直连")
	case len(noUDP) > 0:
		add(LeakUDPFallbackDirect, LeakHopRule, LeakLeak, "UDP 会落到直连",
			fmt.Sprintf("%d/%d 个节点没开 UDP (%s); 命中它们的 UDP (QUIC, STUN) 被 Mihomo 跳过规则, 最后走 DIRECT, WebRTC 露出真实 IP",
				len(noUDP), total, previewNames(noUDP)))
	default:
		add(LeakUDPFallbackDirect, LeakHopRule, LeakWarn, "UDP 兜底",
			"profile 里的节点都开了 UDP; 订阅提供者 (proxy-providers) 里的节点不在静态检查范围, 以实测为准")
	}

	inet6 := len(stringsOf(tun["inet6-address"])) > 0 || config["ipv6"] == true
	switch {
	case !document.TUN:
		add(LeakIPv6Bypass, LeakHopTUN, LeakWarn, "IPv6", "TUN 未开, 主机有 IPv6 时直连")
	case strict:
		policy := "进 TUN 后拒绝"
		if document.Strict.IPv6 == IPv6Proxy {
			policy = "进 TUN 按规则代理"
		}
		add(LeakIPv6Bypass, LeakHopTUN, LeakOK, "IPv6 进 TUN", "严格模式: "+policy)
	case !inet6:
		add(LeakIPv6Bypass, LeakHopTUN, LeakLeak, "IPv6 绕过 TUN",
			"TUN 没有 inet6 地址, 主机有 IPv6 时 IPv6 走 main 表直连 (以内核路由实测为准)")
	default:
		add(LeakIPv6Bypass, LeakHopTUN, LeakOK, "IPv6 进 TUN", "TUN 带 inet6 地址")
	}

	if strict || dns["respect-rules"] == true {
		add(LeakDNSUpstreamDirect, LeakHopDNS, LeakOK, "DNS 上游按规则出站", "respect-rules 开")
	} else {
		add(LeakDNSUpstreamDirect, LeakHopDNS, LeakWarn, "DNS 上游直连",
			"nameserver 从本机网卡直接查询, 解析器看到真实 IP 和查询的域名")
	}

	switch {
	case !document.TUN:
		add(LeakDNSTCPUnhijacked, LeakHopDNS, LeakWarn, "DNS 劫持", "TUN 未开, 不劫持 DNS")
	case strict || hijacksTCP(tun["dns-hijack"]):
		add(LeakDNSTCPUnhijacked, LeakHopDNS, LeakOK, "DNS 全劫持", "UDP 与 TCP 53 都劫持")
	default:
		add(LeakDNSTCPUnhijacked, LeakHopDNS, LeakWarn, "TCP 53 未劫持",
			"只劫持 UDP 53; 走 TCP 53 或自带 DoT/DoH 的程序绕开 Mihomo 的解析")
	}

	if final := finalRule(config["rules"]); final == "" || strings.EqualFold(final, "DIRECT") {
		add(LeakMatchDirect, LeakHopRule, LeakWarn, "兜底规则直连",
			"没有命中任何规则的流量走 DIRECT (MATCH,DIRECT); 冷门站点和新域名不经代理")
	} else {
		add(LeakMatchDirect, LeakHopRule, LeakOK, "兜底规则走代理", "MATCH,"+final)
	}
	return findings
}

// proxiesWithoutUDP lists the profile proxies Mihomo will not send UDP
// through, and how many proxies there are.
func proxiesWithoutUDP(value any) ([]string, int) {
	var names []string
	entries := asList(value)
	for _, entry := range entries {
		proxy, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if _, native := udpNativeTypes[strings.ToLower(fmt.Sprint(proxy["type"]))]; native || proxy["udp"] == true {
			continue
		}
		names = append(names, fmt.Sprint(proxy["name"]))
	}
	return names, len(entries)
}

func previewNames(names []string) string {
	if len(names) <= 3 {
		return strings.Join(names, ", ")
	}
	return strings.Join(names[:3], ", ") + " 等"
}

func stringsOf(value any) []string {
	var out []string
	for _, item := range asList(value) {
		if text := strings.TrimSpace(fmt.Sprint(item)); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func hijacksTCP(value any) bool {
	for _, entry := range stringsOf(value) {
		if strings.HasPrefix(strings.ToLower(entry), "tcp://") {
			return true
		}
	}
	return false
}

// finalRule is the policy of the terminal MATCH / FINAL rule, empty when
// there is none (the compiler then appends MATCH,DIRECT).
func finalRule(value any) string {
	rules := stringsOf(value)
	if len(rules) == 0 {
		return ""
	}
	fields := strings.Split(rules[len(rules)-1], ",")
	head := strings.ToUpper(strings.TrimSpace(fields[0]))
	if (head != "MATCH" && head != "FINAL") || len(fields) < 2 {
		return ""
	}
	return strings.TrimSpace(fields[1])
}
