package checkup

import (
	"fmt"
	"net"
	"strings"
)

// Owners a ProxyBackendFact names (envrepair.Owner*).
const (
	ProxyOwnerHXPxy = "hx-pxy"
	ProxyOwnerVerge = "clash-verge"
)

// local is a manual proxy at a loopback address.
func (b ProxyBackendFact) local() bool {
	if b.Mode != "manual" || b.Port <= 0 {
		return false
	}
	ip := net.ParseIP(strings.Trim(b.Host, "[]"))
	return strings.EqualFold(b.Host, "localhost") || (ip != nil && ip.IsLoopback())
}

func (b ProxyBackendFact) describe() string {
	switch {
	case b.Mode == "none":
		return b.Label + ": 不用代理"
	case b.Mode == "unread":
		return b.Label + ": 读不出来"
	case b.Mode != "manual":
		return b.Label + ": " + b.Mode
	case !b.local():
		return fmt.Sprintf("%s: %s", b.Label, net.JoinHostPort(b.Host, fmt.Sprint(b.Port)))
	case b.Listening:
		return fmt.Sprintf("%s: 127.0.0.1:%d 在听", b.Label, b.Port)
	}
	return fmt.Sprintf("%s: 127.0.0.1:%d 没有程序在听", b.Label, b.Port)
}

func ownerText(owner string) string {
	switch owner {
	case ProxyOwnerHXPxy:
		return "是 hx-pxy 的端口"
	case ProxyOwnerVerge:
		return "是 Clash Verge 的端口"
	}
	return "不知道是哪个程序的端口"
}

// readerText says who breaks when the backend's proxy is dead.
func readerText(backend ProxyBackendFact) string {
	if backend.Reader == "git" {
		return "git 拉 GitHub 会失败"
	}
	return "读它的程序 (如 Firefox) 连不上网"
}

/*
体检与修复环境逐个后端查系统代理死端口
.agents/notes/implemented/feature/2026-12-30-proxy-stale-check.md
*/
func evalSystemProxy(facts Facts) Check {
	backends := facts.ProxyBackends
	var dead, elsewhere []ProxyBackendFact
	var lines []string
	if backends.Ran && backends.Err == "" {
		for _, backend := range backends.Value {
			lines = append(lines, backend.describe())
			if backend.local() && !backend.Listening {
				dead = append(dead, backend)
			} else if backend.Reader == "" && backend.Mode == "manual" && (!backend.local() || backend.Port != facts.Client.Value.MixedPort) {
				elsewhere = append(elsewhere, backend)
			}
		}
	}
	detail := strings.Join(lines, "; ")
	if len(dead) > 0 {
		first := dead[0]
		cause := fmt.Sprintf("%s 指向 127.0.0.1:%d (%s), 那里没有程序在听, %s", first.Label, first.Port, ownerText(first.Owner), readerText(first))
		if len(dead) > 1 {
			cause = fmt.Sprintf("%d 处代理设置指向没有程序在听的端口, 第一处: %s 指向 127.0.0.1:%d, %s", len(dead), first.Label, first.Port, readerText(first))
		}
		check := fail(detail, cause, "打开修复环境: 没人在听的端口改成 hx-pxy 当前端口或不用代理, Clash Verge 和你自己的文件 (如 ~/.gitconfig) 给出命令自己跑", ActionOpenEnvFix)
		for _, backend := range dead {
			if backend.Manual != "" {
				check.Manual = backend.Manual
				break
			}
		}
		return check
	}
	if check, ok := unread(facts.Client, "客户端状态"); ok {
		return check
	}
	client := facts.Client.Value
	proxy := client.SystemProxy
	switch {
	case !proxy.Enabled:
		return skip(joinNonEmpty("; ", "系统代理没开", detail))
	case len(elsewhere) > 0:
		names := make([]string, 0, len(elsewhere))
		for _, backend := range elsewhere {
			names = append(names, backend.Label)
		}
		return warn(detail, fmt.Sprintf("%s 没有指向 hx-pxy 当前的 127.0.0.1:%d, 读它的程序不走 hx-pxy", strings.Join(names, ", "), client.MixedPort),
			"多半是别的代理程序写的: 在那个程序里关掉系统代理, 再在 hx-pxy 里重新打开系统代理", ActionOpenEnvFix)
	case !proxy.Applied:
		return fail(joinNonEmpty("; ", fmt.Sprintf("桌面 (%s) 读回的代理不是 127.0.0.1:%d", proxy.Desktop, client.MixedPort), detail),
			"系统代理开着, 但桌面没在用 hx-pxy 的端口, 浏览器不走代理",
			"打开修复环境清掉指向旧端口的代理设置, 再重新打开系统代理; 若被别的程序改回, 先关掉那个程序", ActionOpenEnvFix)
	}
	if detail == "" {
		detail = fmt.Sprintf("桌面 (%s) 指向 127.0.0.1:%d", proxy.Desktop, client.MixedPort)
	}
	return pass(detail)
}
