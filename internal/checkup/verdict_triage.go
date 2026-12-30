package checkup

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Clock skew limits: VMess and Trojan-family handshakes fail beyond about
// 90 s, and a skew of half that is worth a warning.
const (
	ClockWarnSkew = 30 * time.Second
	ClockFailSkew = 90 * time.Second
	// expirySoon is how early an expiry turns the subscription amber.
	expirySoon = 3 * 24 * time.Hour
)

// Manual commands the checkup offers for what hx-pxy does not change.
const (
	manualNTP        = "sudo timedatectl set-ntp true"
	manualResolvConf = `sudo sed -i '/^nameserver 198\.1[89]\./d' /etc/resolv.conf`
	manualStopVerge  = "pkill -x clash-verge; pkill -x verge-mihomo; sudo systemctl disable --now clash-verge-service"
)

/*
一键体检: 常见故障一句话定位, 一个按钮修复
.agents/notes/implemented/feature/2026-12-30-quick-triage.md
*/
func evalMode(facts Facts) Check {
	if !facts.Client.Ran || facts.Client.Err != "" {
		return skip("客户端状态没读到") // the system proxy and TUN checks say why
	}
	switch facts.Client.Value.Mode {
	case "global":
		return warn("当前是全局模式", "全局模式下国内网站也绕道代理节点, 又慢又容易被风控",
			"切回规则模式: 国内直连, 国外走代理", ActionRuleMode)
	case "direct":
		return warn("当前是直连模式", "直连模式下所有流量都不走代理, 国外网站打不开",
			"切回规则模式", ActionRuleMode)
	}
	return pass("规则模式")
}

func evalClock(facts Facts) Check {
	if !facts.ClockSkew.Ran {
		return skip("这台守护进程不查时间")
	}
	if facts.ClockSkew.Err != "" {
		// DNS or the direct path is down: their own checks say so
		return skip("没读到网站时间 (" + facts.ClockSkew.Err + ")")
	}
	skew := facts.ClockSkew.Value
	seconds := int(skew.Abs().Round(time.Second) / time.Second)
	direction := "快"
	if skew < 0 {
		direction = "慢"
	}
	detail := fmt.Sprintf("本机比网站时间%s %d 秒", direction, seconds)
	switch {
	case skew.Abs() >= ClockFailSkew:
		check := fail(detail, fmt.Sprintf("系统时间%s了 %d 秒, VMess / Trojan 节点握手会失败, HTTPS 也可能报证书错误", direction, seconds),
			"打开自动对时 (NTP)", "")
		check.Manual = manualNTP
		return check
	case skew.Abs() >= ClockWarnSkew:
		check := warn(detail, fmt.Sprintf("系统时间%s了 %d 秒, 再偏一点 VMess 节点就连不上", direction, seconds), "打开自动对时 (NTP)", "")
		check.Manual = manualNTP
		return check
	}
	if seconds == 0 {
		return pass("与网站时间一致")
	}
	return pass(detail)
}

// planCheck is a subscription whose plan ran out: its traffic is used up
// or it expired, by its subscription-userinfo or by its info nodes. The
// second value is false for a plan that is fine.
func planCheck(facts Facts, sources []SourceFact) (Check, bool) {
	for _, source := range sources {
		if !source.Enabled || source.Usage == nil {
			continue
		}
		usage := source.Usage
		if usage.Total > 0 && usage.Used >= usage.Total {
			return planFail(fmt.Sprintf("「%s」已用 %s / 共 %s", source.Name, gigabytes(usage.Used), gigabytes(usage.Total)),
				"订阅「"+source.Name+"」的流量用完了, 节点都不会再通"), true
		}
		if usage.Expire != nil && !facts.Now.IsZero() && usage.Expire.Before(facts.Now) {
			return planFail("「"+source.Name+"」到期 "+usage.Expire.Format("2006-01-02"),
				"订阅「"+source.Name+"」已过期 ("+usage.Expire.Format("2006-01-02")+"), 节点都不会再通"), true
		}
	}
	if facts.InfoNodes.Ran && facts.InfoNodes.Err == "" {
		for _, name := range facts.InfoNodes.Value {
			if gb, ok := remainingTraffic(name); ok && gb <= 0 {
				return planFail("订阅里的「"+name+"」", "订阅的流量用完了, 节点都不会再通"), true
			}
			if expire, ok := expiryDate(name); ok && !facts.Now.IsZero() && expire.Before(facts.Now) {
				return planFail("订阅里的「"+name+"」", "订阅已过期 ("+expire.Format("2006-01-02")+"), 节点都不会再通"), true
			}
		}
	}
	for _, source := range sources {
		if source.Enabled && source.Usage != nil && source.Usage.Expire != nil && !facts.Now.IsZero() &&
			source.Usage.Expire.Sub(facts.Now) < expirySoon {
			date := source.Usage.Expire.Format("2006-01-02")
			return warn("「"+source.Name+"」到期 "+date, "订阅「"+source.Name+"」三天内到期 ("+date+")", "去机场后台续费, 再刷新订阅", ActionRefreshSources), true
		}
	}
	return Check{}, false
}

func planFail(detail, cause string) Check {
	return fail(detail, cause, "去机场后台续费或重置流量, 再刷新订阅", ActionRefreshSources)
}

func gigabytes(bytes int64) string {
	return strconv.FormatFloat(float64(bytes)/(1<<30), 'f', 2, 64) + " GB"
}

var (
	trafficPattern = regexp.MustCompile(`(?i)(剩余流量|流量剩余|remaining|traffic)\s*[:：]?\s*([0-9]+(?:\.[0-9]+)?)\s*([KMGT]?)B?`)
	expiryPattern  = regexp.MustCompile(`(?i)(到期|过期|expire)[^0-9]*([0-9]{4})[-/.年]([0-9]{1,2})[-/.月]([0-9]{1,2})`)
	infoPattern    = regexp.MustCompile(`(?i)剩余流量|流量剩余|到期|过期|套餐|expire|remaining`)
	unitGigabytes  = map[string]float64{"": 1.0 / (1 << 30), "K": 1.0 / (1 << 20), "M": 1.0 / (1 << 10), "G": 1, "T": 1 << 10}
)

// IsInfoNode reports a node name that carries the plan, not a server.
func IsInfoNode(name string) bool { return infoPattern.MatchString(name) }

// remainingTraffic reads "剩余流量：12.5 GB" as gigabytes.
func remainingTraffic(name string) (float64, bool) {
	match := trafficPattern.FindStringSubmatch(name)
	if match == nil {
		return 0, false
	}
	value, err := strconv.ParseFloat(match[2], 64)
	if err != nil {
		return 0, false
	}
	return value * unitGigabytes[strings.ToUpper(match[3])], true
}

// expiryDate reads "套餐到期：2026-12-01" as the end of that day, UTC+8,
// where nearly every such subscription is sold.
func expiryDate(name string) (time.Time, bool) {
	match := expiryPattern.FindStringSubmatch(name)
	if match == nil {
		return time.Time{}, false
	}
	year, _ := strconv.Atoi(match[2])
	month, _ := strconv.Atoi(match[3])
	day, _ := strconv.Atoi(match[4])
	if month < 1 || month > 12 || day < 1 || day > 31 {
		return time.Time{}, false
	}
	return time.Date(year, time.Month(month), day+1, 0, 0, 0, 0, time.FixedZone("CST", 8*3600)), true
}

// fakeNameserver is the first resolv.conf nameserver in the fake-ip pool.
func fakeNameserver(facts Facts) string {
	if !facts.Nameservers.Ran || facts.Nameservers.Err != "" {
		return ""
	}
	for _, server := range facts.Nameservers.Value {
		if addr, err := netip.ParseAddr(server); err == nil && fakeIPPool.Contains(addr.Unmap()) {
			return server
		}
	}
	return ""
}

// tunAnswering reports a TUN, ours or another program's, that could be
// answering a fake-ip nameserver.
func tunAnswering(facts Facts) bool {
	client := facts.Client.Value
	return facts.Client.Ran && facts.Client.Err == "" && (client.TUN.Active || len(client.ForeignTUN) > 0)
}

func evalLeftoverDNS(facts Facts) (Check, bool) {
	server := fakeNameserver(facts)
	if server == "" || tunAnswering(facts) {
		return Check{}, false
	}
	check := fail("/etc/resolv.conf: nameserver "+server+" (假 IP)",
		"/etc/resolv.conf 留着代理的假 DNS "+server+", 现在没有 TUN 回答它, 网页都打不开",
		"删掉这行 nameserver (要 root); 或在修复环境里看还有什么残留", ActionOpenEnvFix)
	check.Manual = manualResolvConf
	return check, true
}

// stoppedRemotes are the remote units set to start that have no process.
func stoppedRemotes(facts Facts, running []string) []string {
	if !facts.RemoteUnits.Ran || facts.RemoteUnits.Err != "" {
		return nil
	}
	var stopped []string
	for _, unit := range facts.RemoteUnits.Value {
		if !containsString(running, strings.TrimSuffix(unit, ".service")) {
			stopped = append(stopped, unit)
		}
	}
	return stopped
}

// shortList names the first three and counts the rest.
func shortList(items []string) string {
	if len(items) <= 3 {
		return strings.Join(items, ", ")
	}
	return fmt.Sprintf("%s 等 %d 个", strings.Join(items[:3], ", "), len(items))
}

// firstLine is a version string up to its first line break.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	return strings.TrimSpace(line)
}
