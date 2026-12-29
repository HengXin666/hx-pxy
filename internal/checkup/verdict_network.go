package checkup

import (
	"fmt"
	"strings"
)

func evalSystemProxy(facts Facts) Check {
	if check, ok := unread(facts.Client, "客户端状态"); ok {
		return check
	}
	proxy := facts.Client.Value.SystemProxy
	switch {
	case !proxy.Enabled:
		return skip("系统代理没开")
	case !proxy.Applied:
		return fail(fmt.Sprintf("桌面 (%s) 读回的代理不是 127.0.0.1:%d", proxy.Desktop, facts.Client.Value.MixedPort),
			"系统代理开着, 但桌面没在用 hx-pxy 的端口, 浏览器不走代理",
			"打开修复环境清掉指向旧端口的代理设置, 再重新打开系统代理; 若被别的程序改回, 先关掉那个程序", ActionOpenEnvFix)
	}
	return pass(fmt.Sprintf("桌面 (%s) 指向 127.0.0.1:%d", proxy.Desktop, facts.Client.Value.MixedPort))
}

// tunActiveCauses are the plain causes of tun.activeReason.
var tunActiveCauses = map[string]string{
	"dataplane_not_running": "数据面没在运行, TUN 没开起来",
	"withheld":              "另一个 TUN 在, hx-pxy 没开自己的 TUN",
	"device_down":           "TUN 网卡不存在或没启用",
}

func evalTUN(facts Facts) Check {
	if check, ok := unread(facts.Client, "客户端状态"); ok {
		return check
	}
	client := facts.Client.Value
	tun := client.TUN
	switch {
	case !tun.Enabled:
		return skip("TUN 没开")
	case !tun.Available:
		cause := "这台机器开不了 TUN (" + tun.Reason + ")"
		if tun.Reason == "no_capability" {
			cause = "hx-pxy 没有建 TUN 的权限"
		}
		return fail("不可用: "+tun.Reason, cause, "重新运行安装脚本授予权限, 或改用系统代理", "")
	case !tun.Active:
		cause := tunActiveCauses[tun.ActiveReason]
		if cause == "" {
			cause = "TUN 开着但没有生效 (" + tun.ActiveReason + ")"
		}
		return fail("开关已开, 实际未生效: "+tun.ActiveReason, cause, "看「冲突」; 清掉后重新应用配置", ActionApplyConfig)
	}
	route := facts.RouteDevice
	switch {
	case route.Ran && route.Err == "" && route.Value != ManagedTUNDevice && client.Coexist == "":
		return fail("公网地址走 "+route.Value+", 不走 "+ManagedTUNDevice, "TUN 开着, 但默认路由被 "+route.Value+" 占着",
			"关掉占路由的程序 (常见是 Clash Verge 的 Meta), 再重新应用配置", ActionApplyConfig)
	case route.Ran && route.Err != "":
		return pass(ManagedTUNDevice + " 已启用 (路由没读到: " + route.Err + ")")
	case route.Ran && client.Coexist != "":
		return pass(ManagedTUNDevice + " 已启用, 与别的 TUN 共存, 公网走 " + route.Value)
	}
	return pass(ManagedTUNDevice + " 已启用, 公网地址走它")
}

func evalDNS(facts Facts) Check {
	if check, ok := unread(facts.DNS, "DNS"); ok {
		if facts.DNS.Err != "" && facts.DNS.Err != ErrTimeout {
			return fail("解析 "+facts.DNS.Value.Host+" 失败: "+facts.DNS.Err, "系统 DNS 解析不了域名, 网页都打不开",
				"检查网络; 开着 TUN 时重新应用配置让 DNS 劫持生效", ActionApplyConfig)
		}
		return check
	}
	dns := facts.DNS.Value
	answer := "真实地址"
	if dns.FakeIP {
		answer = "fake-ip"
	}
	detail := fmt.Sprintf("%s → %s (%s, %d ms)", dns.Host, strings.Join(dns.Addrs, ", "), answer, dns.Ms)
	client := facts.Client.Value
	if facts.Client.Ran && facts.Client.Err == "" && client.TUN.Active && client.Coexist == "" && !dns.FakeIP {
		return warn(detail, "TUN 开着但系统 DNS 没被劫持, 分流按域名的规则可能不准", "重新应用配置; 检查 /etc/resolv.conf 是否被别的程序接管", ActionApplyConfig)
	}
	return pass(detail)
}

func evalDirect(facts Facts) Check {
	if check, ok := unread(facts.Direct, "直连测试"); ok {
		return check
	}
	if facts.Direct.Value <= 0 {
		return fail("DIRECT 测 generate_204 无应答", "本机直连上不了网, 问题在本机网络或上游, 不在代理",
			"先打开修复环境看有没有代理残留 (指向空表的 ip rule); 没有就检查网线 / Wi-Fi / 路由器", ActionOpenEnvFix)
	}
	return pass(fmt.Sprintf("DIRECT %d ms", facts.Direct.Value))
}

func evalProxy(facts Facts) Check {
	if check, ok := unread(facts.Exit, "出口测试"); ok {
		return check
	}
	exit := facts.Exit.Value
	route := exit.Rule
	if len(exit.Chain) > 0 {
		route = joinNonEmpty(" → ", route, strings.Join(exit.Chain, " → "))
	}
	switch exit.Exit {
	case "":
		return warn(exit.Host+" 的出口不明", "规则没有选出出口", "在「规则」里看 "+exit.Host+" 命中哪条", "")
	case "DIRECT":
		return pass(exit.Host + " 按规则直连 (" + route + ")")
	case "REJECT", "REJECT-DROP":
		return fail(exit.Host+" 被规则拒绝 ("+route+")", "规则把 "+exit.Host+" 拒绝了", "在「规则」里改掉这条", "")
	}
	if exit.Ms <= 0 {
		return fail(fmt.Sprintf("%s 经 %s 无应答 (%s)", exit.Host, exit.Exit, route),
			"规则选的出口节点 "+exit.Exit+" 不通", "在代理组里换一个节点, 或对组测速选最快的", "")
	}
	detail := fmt.Sprintf("%s 经 %s %d ms (%s)", exit.Host, exit.Exit, exit.Ms, route)
	if exit.Ms >= SlowExitMs {
		return warn(detail, "出口节点 "+exit.Exit+" 很慢", "在代理组里换一个更快的节点", "")
	}
	return pass(detail)
}

// remoteComms are the remote tunnel processes the remote check reports.
var remoteComms = []string{"hxoad", "cloudflared"}

func evalRemote(facts Facts) Check {
	if check, ok := unread(facts.Processes, "进程列表"); ok {
		return check
	}
	var found []string
	for _, process := range facts.Processes.Value {
		if containsString(remoteComms, process.Comm) && !containsString(found, process.Comm) {
			found = append(found, process.Comm)
		}
	}
	if len(found) == 0 {
		return skip("没有远程隧道 (hxoad / cloudflared) 在运行")
	}
	return pass(strings.Join(found, ", ") + " 在运行")
}
