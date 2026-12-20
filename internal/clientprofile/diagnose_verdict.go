package clientprofile

import (
	"fmt"
	"strings"
)

// Verdicts of DiagnoseResult (CLIENT_API §3.7, docs/CLIENT.md 排查).
const (
	VerdictOK            = "ok"
	VerdictBlockedByRule = "blocked_by_rule"
	VerdictLocalSlow     = "local_slow"
	VerdictDNSSlow       = "dns_slow"
	VerdictNodeDown      = "node_down"
	VerdictNodeSlow      = "node_slow"
	VerdictTargetSlow    = "target_slow"
)

// Thresholds of the verdict, in milliseconds. A loopback connect or the
// local CONNECT answer above a few ms already means the process is starved;
// the remote ones leave room for a cross-border round trip.
const (
	// LocalSlowMs: TCP connect to the mixed port on 127.0.0.1.
	LocalSlowMs = 50
	// ConnectSlowMs: the local listener answering CONNECT (Mihomo answers it
	// before it dials anything, so this is still local).
	ConnectSlowMs = 100
	// ControllerSlowMs: one round trip to Mihomo's controller socket.
	ControllerSlowMs = 300
	// DNSSlowMs: the data plane's resolver for the host (includes the
	// controller round trip).
	DNSSlowMs = 400
	// Node204SlowMs: the node's URL test against generate_204 (a fresh
	// connection: handshake with the node plus one request).
	Node204SlowMs = 1000
	// NodeVsDirectFactor, NodeVsDirectMarginMs: the node reaching the target
	// is slow when it takes more than factor × DIRECT and margin more.
	NodeVsDirectFactor   = 2
	NodeVsDirectMarginMs = 500
	// TargetSlowMs: a URL test of the target (through DIRECT or a healthy
	// node) above this is the target being slow.
	TargetSlowMs = 1500
	// TTFBSlowMs: the diagnosis request's first byte, counted from its start.
	TTFBSlowMs = 3000
)

// diagnoseFacts are the measurements the verdict reads; a zero Ms is a
// failure or a step that did not run.
type diagnoseFacts struct {
	ControllerOK bool
	ControllerMs int
	DNSOK        bool
	DNSSkipped   bool
	DNSMs        int
	LocalOK      bool
	LocalSkipped bool
	LocalMs      int
	ConnectMs    int
	RequestOK    bool
	TTFBMs       int
	Exit         string // chains[0]; empty when the connection was not found
	DialError    string // the data plane's error dialling Exit (diagnose_log.go)
	NodeTested   bool
	Node204Ms    int
	NodeTargetMs int
	DirectTested bool
	DirectMs     int
}

// diagnoseVerdict names the slowest part and says it in one Chinese line.
// The checks run from the near end outwards: a fault close to the user
// explains everything behind it.
func diagnoseVerdict(f diagnoseFacts) (string, string) {
	exitUpper := strings.ToUpper(f.Exit)
	proxied := f.Exit != "" && !isBuiltinExit(f.Exit)
	switch {
	case strings.HasPrefix(exitUpper, "REJECT"):
		return VerdictBlockedByRule, "规则把这个地址拒绝了 (" + f.Exit + "), 不是网络慢; 在 规则 页改这条规则"
	case !f.ControllerOK:
		return VerdictLocalSlow, "Mihomo 控制器没有应答, hx-pxy 本机这一段出了问题; 看 日志 页或重启客户端"
	case f.ControllerMs > ControllerSlowMs:
		return VerdictLocalSlow, fmt.Sprintf("Mihomo 控制器一次往返 %d ms (> %d), hx-pxy 本机很忙", f.ControllerMs, ControllerSlowMs)
	case !f.LocalSkipped && !f.LocalOK:
		return VerdictLocalSlow, "本机混合端口连不上, 程序的请求进不了 hx-pxy"
	case !f.LocalSkipped && f.LocalMs > LocalSlowMs:
		return VerdictLocalSlow, fmt.Sprintf("连本机混合端口用了 %d ms (> %d), hx-pxy / Mihomo 本机接入慢", f.LocalMs, LocalSlowMs)
	case f.ConnectMs > ConnectSlowMs:
		return VerdictLocalSlow, fmt.Sprintf("本机监听器应答 CONNECT 用了 %d ms (> %d), hx-pxy / Mihomo 本机慢", f.ConnectMs, ConnectSlowMs)
	case !f.RequestOK && f.DialError != "" && proxied:
		// The data plane could not reach the exit at all: nothing behind it
		// (DNS of the target, the target) was ever tried.
		return VerdictNodeDown, "出口 " + f.Exit + " 拨号失败: " + shortDialError(f.DialError) + "; 节点 (或它背后的代理) 不可用, 换一个节点"
	case !f.DNSSkipped && !f.DNSOK:
		return VerdictDNSSlow, "Mihomo 的 DNS 解析不出这个域名; 检查配置里的 nameserver"
	case !f.DNSSkipped && f.DNSMs > DNSSlowMs:
		return VerdictDNSSlow, fmt.Sprintf("DNS 解析用了 %d ms (> %d), 慢在 DNS; 检查配置里的 nameserver", f.DNSMs, DNSSlowMs)
	case proxied && f.NodeTested && f.Node204Ms == 0:
		return VerdictNodeDown, "节点 " + f.Exit + " 连 generate_204 都超时, 节点不可用; 换一个节点"
	case proxied && f.NodeTested && f.Node204Ms > Node204SlowMs:
		return VerdictNodeSlow, fmt.Sprintf("节点 %s 测 generate_204 用了 %d ms (> %d), 节点本身慢; 换一个节点", f.Exit, f.Node204Ms, Node204SlowMs)
	case proxied && f.NodeTargetMs > 0 && f.DirectMs > 0 &&
		f.NodeTargetMs > NodeVsDirectFactor*f.DirectMs && f.NodeTargetMs-f.DirectMs > NodeVsDirectMarginMs:
		return VerdictNodeSlow, fmt.Sprintf("经节点 %s 访问目标 %d ms, 直连只要 %d ms, 慢在节点到目标这一段; 换节点或让它直连", f.Exit, f.NodeTargetMs, f.DirectMs)
	}
	if verdict, summary, slow := targetVerdict(f, proxied); slow {
		return verdict, summary
	}
	return VerdictOK, "各段都正常: 本机, DNS, 节点与目标都没有明显变慢"
}

// targetVerdict: what is left once the local path, DNS and the node are
// fine is the target itself.
func targetVerdict(f diagnoseFacts, proxied bool) (string, string, bool) {
	directSlow := f.DirectTested && (f.DirectMs == 0 || f.DirectMs > TargetSlowMs)
	switch {
	case proxied && (f.NodeTargetMs == 0 || f.NodeTargetMs > TargetSlowMs) && (directSlow || !f.DirectTested):
		return VerdictTargetSlow, "节点本身正常, 但经节点与直连访问目标都慢或失败, 慢在目标网站", true
	case proxied && f.NodeTargetMs > TargetSlowMs:
		return VerdictTargetSlow, fmt.Sprintf("经节点访问目标用了 %d ms (> %d), 目标响应慢", f.NodeTargetMs, TargetSlowMs), true
	case !f.RequestOK && f.DialError != "" && f.Exit != "" && !proxied:
		return VerdictTargetSlow, "这个地址走 " + f.Exit + ", 连目标失败: " + shortDialError(f.DialError) + "; 目标网站不可达或本地网络有问题", true
	case f.Exit != "" && !proxied && directSlow:
		return VerdictTargetSlow, "这个地址走直连, 直连访问目标就慢或失败, 慢在目标网站或本地网络", true
	case !f.RequestOK:
		return VerdictTargetSlow, "请求失败, 而本机与 DNS 都正常; 目标网站拒绝或不稳定", true
	case f.TTFBMs > TTFBSlowMs:
		return VerdictTargetSlow, fmt.Sprintf("首字节用了 %d ms (> %d), 而本机, DNS 与节点都正常; 目标网站响应慢", f.TTFBMs, TTFBSlowMs), true
	}
	return "", "", false
}
