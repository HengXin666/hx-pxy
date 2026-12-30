package checkup

import (
	"fmt"
	"sort"
	"strings"
)

// ManagedTUNDevice is the TUN device hx-pxy's Mihomo opens.
const ManagedTUNDevice = "hx-pxy-tun"

// SlowExitMs is the URL test above which the exit counts as slow (the
// staged diagnosis' Node204SlowMs).
const SlowExitMs = 1000

func pass(detail string) Check { return Check{Status: StatusPass, Detail: detail} }

func skip(detail string) Check { return Check{Status: StatusSkip, Detail: detail} }

func fail(detail, cause, fix, action string) Check {
	return Check{Status: StatusFail, Detail: detail, Cause: cause, Fix: fix, Action: action}
}

func warn(detail, cause, fix, action string) Check {
	return Check{Status: StatusWarn, Detail: detail, Cause: cause, Fix: fix, Action: action}
}

// unread is a layer whose source failed or ran out of time.
func unread[T any](probe Probe[T], what string) (Check, bool) {
	switch {
	case !probe.Ran:
		return skip(what + "不在这台守护进程上"), true
	case probe.Err == ErrTimeout:
		return warn("读取超时", what+"在时限内没有回答", "稍后再诊断一次; 一直超时就看守护进程日志", ""), true
	case probe.Err != "":
		return warn("读取失败: "+probe.Err, what+"读不出来", "看守护进程日志", ""), true
	}
	return Check{}, false
}

func evalDaemon(facts Facts) Check {
	profile := facts.Daemon.Profile
	if profile == "" {
		profile = "server"
	}
	return pass(fmt.Sprintf("hx-pxyd %s 在运行 (%s 形态)", facts.Daemon.Version, profile))
}

func evalMihomo(facts Facts) Check {
	plane := facts.Dataplane
	switch {
	case !plane.Available:
		return fail("找不到 Mihomo 可执行文件", "数据面没有安装", "重新安装 hx-pxy, 它自带 Mihomo", "")
	case !plane.Running:
		detail := "状态 " + plane.State
		if plane.LastError != "" {
			detail += ": " + plane.LastError
		}
		return fail(detail, "Mihomo 没在运行, 所有代理都不通", "看「配置」的错误; 修好后重新应用配置", ActionApplyConfig)
	case plane.Degraded != "":
		return warn("版本 "+firstLine(plane.Version)+", 用的是上次能用的配置", "这次启动还没有配置被接受, Mihomo 在跑旧配置",
			"看「配置」的错误并修好", ActionApplyConfig)
	}
	detail := fmt.Sprintf("版本 %s, PID %d", firstLine(plane.Version), plane.PID)
	if len(plane.DrainingPIDs) > 0 {
		detail += fmt.Sprintf(", %d 个旧进程在送完老连接", len(plane.DrainingPIDs))
	}
	return pass(detail)
}

func evalConfig(facts Facts) Check {
	plane := facts.Dataplane
	if facts.Client.Ran && facts.Client.Err == "" && facts.Client.Value.LastApplyError != "" {
		return fail(facts.Client.Value.LastApplyError, "最近一次应用配置失败, 数据面还在用上一版",
			"打开「配置」看是哪个 profile 或增强层写错了, 改好再应用", ActionApplyConfig)
	}
	if plane.LastError != "" {
		return fail(plane.LastError, "最近一次应用配置失败, 数据面还在用上一版", "改好配置再应用", ActionApplyConfig)
	}
	if plane.ClientLayerError != "" {
		return warn(plane.ClientLayerError, "客户端层合并失败, 只跑了服务端的监听器", "检查当前 profile", ActionApplyConfig)
	}
	return pass("配置已被数据面接受")
}

func evalSubscriptions(facts Facts) Check {
	var sources []SourceFact
	if facts.Subscriptions.Ran && facts.Subscriptions.Err == "" {
		sources = append(sources, facts.Subscriptions.Value...)
	}
	if facts.Client.Ran && facts.Client.Err == "" {
		sources = append(sources, facts.Client.Value.Profiles...)
	}
	var failing []string
	activeFailing := false
	for _, source := range sources {
		if !source.Enabled || source.FailureCode == "" {
			continue
		}
		failing = append(failing, fmt.Sprintf("%s (%s)", source.Name, source.FailureCode))
		activeFailing = activeFailing || source.Active
	}
	if check, ok := withheldCheck(facts, failing); ok {
		return check
	}
	if check, ok := planCheck(facts, sources); ok {
		return check
	}
	switch {
	case activeFailing:
		return warn(failingText(failing), "当前 profile 刷新失败, 用的是上次成功的快照", "检查订阅链接是否过期, 再刷新", ActionRefreshSources)
	case len(failing) > 0:
		return warn(failingText(failing), "有订阅刷新失败, 用的是上次成功的快照", "检查订阅链接是否过期, 再刷新", ActionRefreshSources)
	}
	if check, ok := unread(facts.Subscriptions, "订阅列表"); ok && !facts.Client.Ran {
		return check
	}
	if len(sources) == 0 {
		return skip("没有订阅")
	}
	return pass(fmt.Sprintf("%d 个订阅都刷新成功", len(sources)))
}

// withheldCheck reports listeners the running document leaves out. A failing
// subscription is the likely cause while one fails: refreshing may bring the
// nodes back. Otherwise the subscriptions are fine and simply stopped carrying
// the pinned nodes, so blaming them sends the owner to the wrong page; the fix
// is moving the pins (repin_listeners) or deleting the listeners. Either way
// the owner's own traffic is unaffected, so with no failing subscription it is
// a warning, not a broken chain.
// withheldPinned is mihomo.WithheldPinnedNodeUnavailable.
const withheldPinned = "pinned_node_unavailable"

/*
钉住的节点被订阅下线后, 体检说实话并给一键改钉
.agents/notes/implemented/bug-fix/2026-12-30-retired-pins-repin.md
*/
func withheldCheck(facts Facts, failing []string) (Check, bool) {
	withheld := withheldText(facts.Dataplane.Withheld)
	if withheld == "" {
		return Check{}, false
	}
	if len(failing) > 0 {
		return fail(joinNonEmpty("; ", withheld, failingText(failing)), "订阅刷新失败, 节点缺失, "+withheld,
			"在「订阅」里看失败原因 (如 HTTP 403 是令牌过期, 去机场后台换新链接), 修好后刷新", ActionRefreshSources), true
	}
	pins := facts.Pins.Value
	if !facts.Pins.Ran || facts.Pins.Err != "" || len(pins) == 0 {
		return warn(withheld, "有监听器被扣下, 走它们的程序连不上; 订阅都正常", "在「监听器」里看这些监听器", ""), true
	}
	movable := 0
	for _, pin := range pins {
		if pin.Replacement != "" {
			movable++
		}
	}
	others := make(map[string]int, len(facts.Dataplane.Withheld))
	for reason, count := range facts.Dataplane.Withheld {
		if reason != withheldPinned {
			others[reason] = count
		}
	}
	detail := joinNonEmpty("; ", fmt.Sprintf("%d 个监听器钉住的节点已下线 (例: %s)", len(pins), pinExamples(pins, 3)), withheldText(others))
	cause := "订阅都正常, 但这些监听器钉住的节点已被订阅换掉或停用, 走它们的程序连不上"
	if movable == 0 {
		return warn(detail, cause, "同地区没有能用的节点; 在「监听器」里换节点或删掉不用的", ""), true
	}
	fix := fmt.Sprintf("把 %d 个改钉到同地区能用的节点", movable)
	if movable < len(pins) {
		fix += fmt.Sprintf(", 另 %d 个同地区没有能用的节点, 在「监听器」里处理", len(pins)-movable)
	}
	return warn(detail, cause, fix, ActionRepinListeners), true
}

func pinExamples(pins []PinFact, limit int) string {
	parts := make([]string, 0, limit)
	for _, pin := range pins {
		if len(parts) == limit {
			break
		}
		parts = append(parts, pin.Listener+" → "+pin.Node)
	}
	text := strings.Join(parts, ", ")
	if len(pins) > limit {
		text += " …"
	}
	return text
}

func withheldText(withheld map[string]int) string {
	reasons := make([]string, 0, len(withheld))
	for reason, count := range withheld {
		if count > 0 {
			reasons = append(reasons, fmt.Sprintf("%d 个监听器被扣下 (%s)", count, reason))
		}
	}
	sort.Strings(reasons)
	return strings.Join(reasons, ", ")
}

func failingText(failing []string) string {
	if len(failing) == 0 {
		return ""
	}
	return "刷新失败: " + strings.Join(failing, ", ")
}

func joinNonEmpty(separator string, parts ...string) string {
	kept := parts[:0:0]
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, separator)
}

// foreignMihomoComms are process names of a Mihomo that is not ours.
var foreignMihomoComms = []string{"mihomo", "verge-mihomo", "verge-mihomo-al", "clash", "clash-meta"}

func evalConflicts(facts Facts) Check {
	client := facts.Client.Value
	clientRead := facts.Client.Ran && facts.Client.Err == ""
	if clientRead && (client.Verge.ServiceActive || len(client.Verge.Processes) > 0) {
		detail := "Clash Verge 在运行"
		if len(client.Verge.Processes) > 0 {
			detail += ": " + strings.Join(client.Verge.Processes, ", ")
		}
		check := fail(detail, "Clash Verge 还在运行, 和 hx-pxy 抢端口和路由", "退出 Clash Verge 并停掉 clash-verge-service, 或让 hx-pxy 接管", "")
		check.Manual = manualStopVerge
		return check
	}
	if clientRead && len(client.ForeignTUN) > 0 && client.Coexist == "" {
		return fail("别的 TUN: "+strings.Join(client.ForeignTUN, ", "), "另一个程序的 TUN 占着路由",
			"关掉那个程序的 TUN, 或在 hx-pxy 里关 TUN 只用系统代理", "")
	}
	ours := map[int]bool{facts.Dataplane.PID: true}
	for _, pid := range facts.Dataplane.DrainingPIDs {
		ours[pid] = true
	}
	var others []string
	if facts.Processes.Ran && facts.Processes.Err == "" {
		for _, process := range facts.Processes.Value {
			if !ours[process.PID] && containsString(foreignMihomoComms, process.Comm) {
				others = append(others, fmt.Sprintf("%s (PID %d)", process.Comm, process.PID))
			}
		}
	}
	var conflicts []string
	for _, conflict := range facts.Dataplane.Conflicts {
		text := fmt.Sprintf("%s 端口 %d 被 %s 占用", conflict.Endpoint, conflict.Port, orUnknown(conflict.Comm))
		if conflict.MovedTo > 0 {
			text += fmt.Sprintf(", 改用 %d", conflict.MovedTo)
		}
		conflicts = append(conflicts, text)
	}
	switch {
	case len(others) > 0:
		return warn("别的 Mihomo: "+shortList(others), "另一个 Mihomo 在跑, 可能抢端口或 TUN",
			"打开修复环境: hx-pxy 自己留下的旧 Mihomo 可以结束, 别人的只列出来", ActionOpenEnvFix)
	case len(conflicts) > 0:
		return warn(strings.Join(conflicts, "; "), "有端口被别的程序占着, 那些监听器没开或换了端口", "停掉占端口的程序, 或在设置里换端口", ActionApplyConfig)
	case clientRead && len(client.ForeignTUN) > 0:
		return pass("别的 TUN " + strings.Join(client.ForeignTUN, ", ") + " 在, hx-pxy 已让路共存")
	}
	return pass("没有 Clash Verge, 别的 TUN, 别的 Mihomo 或端口冲突")
}

func orUnknown(text string) string {
	if text == "" {
		return "未知进程"
	}
	return text
}

func containsString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}
