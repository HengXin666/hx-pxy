package envrepair

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/sysproxy"
)

// OwnTUNDevice is the TUN hx-pxy's Mihomo opens (mihomo.managedTUNDevice).
const OwnTUNDevice = "hx-pxy-tun"

// ruleRange is a block of ip rules one program's auto-route owns, and the
// table those rules send traffic to. A block counts as left over only when
// its table has no routes and its owner is gone.
type ruleRange struct {
	owner      string
	low, high  uint32
	table      uint32
	protocol   uint8 // non-zero: only rules carrying this protocol
	ownerAlive func(Facts) bool
	// reportOnly: not hx-pxy's; listed, never changed.
	reportOnly bool
}

// ruleRanges: hx-pxy's auto-route (compiler_tun.go: table 2468, rules from
// 9100), its TUN bypass rules (8990, protocol 161, lookup main) and Clash
// / Mihomo defaults (table 2022, rules from 9000). hx-pxy runs beside Clash
// Verge and never changes anything of Clash's: its block is only reported,
// and only when no TUN exists at all.
var ruleRanges = []ruleRange{
	{owner: "hx-pxy", low: 9100, high: 9110, table: 2468, ownerAlive: ownTUNAlive},
	{owner: "hx-pxy TUN 绕过", low: 8990, high: 8990, protocol: 0xa1, ownerAlive: ownTUNAlive},
	{owner: "Clash", low: 9000, high: 9010, table: 2022, ownerAlive: func(f Facts) bool { return len(f.TUNLinks) > 0 }, reportOnly: true},
}

func ownTUNAlive(f Facts) bool {
	return f.Daemon.TUNActive || slices.Contains(f.TUNLinks, OwnTUNDevice)
}

// detectors run in this order; each looks only at Facts.
var detectors = []func(Facts) []Action{
	detectDesktopProxy,
	detectEnvironmentFiles,
	detectIPRules,
	detectStaleMihomo,
	detectForeignPorts,
	detectResolvConf,
}

// PlanFacts lists every repair the facts call for.
/*
一键修复环境: 预览后带备份清理代理残留, 可撤销
.agents/notes/implemented/feature/2026-12-29-env-repair.md
*/
func PlanFacts(facts Facts) []Action {
	actions := []Action{}
	for _, detect := range detectors {
		actions = append(actions, detect(facts)...)
	}
	return actions
}

func portLive(f Facts, port int) bool {
	_, ok := f.Listening[port]
	return ok
}

func detectDesktopProxy(f Facts) []Action {
	if f.Desktop == nil {
		return nil
	}
	port, ok := sysproxy.LocalProxyPort(f.Desktop.Desktop, f.Desktop.Values)
	if !ok || portLive(f, port) {
		return nil
	}
	id := fmt.Sprintf("system_proxy:%s:%d", f.Desktop.Desktop, port)
	if !slices.Contains(f.Daemon.Ports, port) {
		return []Action{{ID: id, Kind: KindSystemProxy, Privilege: PrivilegeReport, Target: f.Desktop.Desktop, step: Step{Op: OpNone},
			Summary: fmt.Sprintf("桌面系统代理指向 127.0.0.1:%d, 没有程序在听; 不是 hx-pxy 的端口, 只报告", port)}}
	}
	off := DesktopProxy{Desktop: f.Desktop.Desktop, Values: sysproxy.ProxyOff(f.Desktop.Desktop, f.Desktop.Values)}
	return []Action{{
		ID: id, Kind: KindSystemProxy, Privilege: PrivilegeUser,
		Target:   f.Desktop.Desktop,
		Summary:  fmt.Sprintf("桌面系统代理指向 127.0.0.1:%d, 已经没有程序在听; 关掉系统代理", port),
		Undoable: true, step: Step{Op: OpDesktop, DesktopAfter: off},
	}}
}

var proxyVariables = []string{"http_proxy", "https_proxy", "all_proxy", "ftp_proxy"}

// deadProxyLine reports a VAR=URL line whose proxy is a dead loopback port.
func deadProxyLine(f Facts, line string) (int, bool) {
	key, value, found := strings.Cut(strings.TrimSpace(line), "=")
	if !found || !slices.Contains(proxyVariables, strings.ToLower(strings.TrimSpace(key))) {
		return 0, false
	}
	value = strings.Trim(strings.TrimSpace(value), `"'`)
	if !strings.Contains(value, "://") {
		value = "http://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil {
		return 0, false
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil || !loopback(parsed.Hostname()) || portLive(f, port) {
		return 0, false
	}
	return port, true
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// detectEnvironmentFiles drops proxy variables at a dead loopback port of
// hx-pxy's from environment.d files; a file left with nothing but comments,
// blank lines and no_proxy is removed. Dead ports of another program are
// only reported.
func detectEnvironmentFiles(f Facts) []Action {
	var actions []Action
	for _, file := range f.EnvironmentFiles {
		var kept []string
		ours, foreign := map[int]bool{}, map[int]bool{}
		meaningful := false
		scanner := bufio.NewScanner(bytes.NewReader(file.Content))
		for scanner.Scan() {
			line := scanner.Text()
			if port, dead := deadProxyLine(f, line); dead {
				if slices.Contains(f.Daemon.Ports, port) {
					ours[port] = true
					continue
				}
				foreign[port] = true
			}
			kept = append(kept, line)
			trimmed := strings.TrimSpace(line)
			key, _, _ := strings.Cut(trimmed, "=")
			if trimmed != "" && !strings.HasPrefix(trimmed, "#") && !strings.EqualFold(strings.TrimSpace(key), "no_proxy") {
				meaningful = true
			}
		}
		name := filepath.Base(file.Path)
		if len(ours) > 0 {
			var after []byte
			if meaningful {
				after = []byte(strings.Join(kept, "\n") + "\n")
			}
			actions = append(actions, Action{
				ID: "environment_file:" + file.Path, Kind: KindEnvironmentFile, Privilege: PrivilegeUser, Target: file.Path,
				Summary:  fmt.Sprintf("%s 里的代理变量指向 hx-pxy 已不在听的端口 %s; 删掉这些变量", name, portList(ours)),
				Undoable: true, step: Step{Op: OpWriteFile, Path: file.Path, After: after},
			})
		}
		if len(foreign) > 0 {
			actions = append(actions, Action{
				ID: "environment_file_foreign:" + file.Path, Kind: KindEnvironmentFile, Privilege: PrivilegeReport, Target: file.Path,
				Summary: fmt.Sprintf("%s 里的代理变量指向没人听的端口 %s; 不是 hx-pxy 的, 只报告", name, portList(foreign)),
				step:    Step{Op: OpNone},
			})
		}
	}
	return actions
}

func portList(ports map[int]bool) string {
	list := make([]string, 0, len(ports))
	for port := range ports {
		list = append(list, strconv.Itoa(port))
	}
	slices.Sort(list)
	return strings.Join(list, ", ")
}

func detectIPRules(f Facts) []Action {
	var actions []Action
	for _, block := range ruleRanges {
		if block.ownerAlive(f) || (block.table != 0 && f.TableRoutes[block.table] > 0) {
			continue
		}
		for _, rule := range f.Rules {
			if rule.Priority < block.low || rule.Priority > block.high || (block.protocol != 0 && rule.Protocol != block.protocol) {
				continue
			}
			actions = append(actions, ruleAction(block, rule))
		}
	}
	return actions
}

func ruleAction(block ruleRange, rule Rule) Action {
	digest := sha256.Sum256(rule.Raw)
	family, flag := "inet", ""
	if rule.Family == 10 { // AF_INET6
		family, flag = "inet6", "-6 "
	}
	target := fmt.Sprintf("%s priority %d table %d", family, rule.Priority, rule.Table)
	summary := fmt.Sprintf("%s 留下的 ip rule (%s), 所有者已不在; 删除", block.owner, target)
	if block.table != 0 {
		summary = fmt.Sprintf("%s 留下的 ip rule (%s), 表 %d 已空; 删除", block.owner, target, block.table)
	}
	id := fmt.Sprintf("ip_rule:%s:%d:%s", family, rule.Priority, hex.EncodeToString(digest[:4]))
	if block.reportOnly {
		return Action{ID: id, Kind: KindIPRule, Privilege: PrivilegeReport, Target: target, step: Step{Op: OpNone},
			Summary: fmt.Sprintf("%s 的 ip rule (%s) 指向空表 %d; 不属于 hx-pxy, 只报告", block.owner, target, block.table)}
	}
	return Action{
		ID:   id,
		Kind: KindIPRule, Privilege: PrivilegeNetAdmin, Target: target, Summary: summary,
		Manual:   fmt.Sprintf("sudo ip %srule del priority %d", flag, rule.Priority),
		Undoable: true, step: Step{Op: OpDeleteRule, Rule: rule.Raw},
	}
}

// servesDirectory reports a Mihomo command line run with -d dir (not -t).
func servesDirectory(args []string, dir string) bool {
	if dir == "" || slices.Contains(args, "-t") {
		return false
	}
	for index := 1; index+1 < len(args); index++ {
		if args[index] == "-d" && filepath.Clean(args[index+1]) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

// stale is a Mihomo of this user serving our runtime directory that is not
// the one hx-pxyd manages. Verge's verge-mihomo never matches: its -d is
// Verge's own directory.
func stale(f Facts, process Process) bool {
	return f.Daemon.MihomoKnown && process.UID == f.Daemon.SelfUID && !slices.Contains(f.Daemon.Mihomo, process.PID) &&
		strings.Contains(process.Comm, "mihomo") && servesDirectory(process.Args, f.Daemon.RuntimeDir)
}

func detectStaleMihomo(f Facts) []Action {
	var actions []Action
	for _, process := range f.Processes {
		if !stale(f, process) {
			continue
		}
		actions = append(actions, Action{
			ID: fmt.Sprintf("stale_mihomo:%d:%d", process.PID, process.StartTime), Kind: KindStaleMihomo,
			Privilege: PrivilegeUser, Target: fmt.Sprintf("pid %d", process.PID),
			Summary: fmt.Sprintf("hx-pxy 以前留下的 Mihomo (pid %d) 还在跑, 不是当前托管的那个; 结束它", process.PID),
			step:    Step{Op: OpTerminate, PID: process.PID, StartTime: process.StartTime},
		})
	}
	return actions
}

// detectForeignPorts reports our configured ports held by a process that
// is neither our Mihomo nor a stale one (which detectStaleMihomo ends).
func detectForeignPorts(f Facts) []Action {
	if !f.Daemon.MihomoKnown {
		return nil
	}
	byPID := make(map[int]Process, len(f.Processes))
	for _, process := range f.Processes {
		byPID[process.PID] = process
	}
	var actions []Action
	for _, port := range f.Daemon.Ports {
		socket, listening := f.Listening[port]
		if !listening || (socket.PID != 0 && slices.Contains(f.Daemon.Mihomo, socket.PID)) {
			continue
		}
		process, known := byPID[socket.PID]
		// An unreadable holder of our own uid is most likely our setcap
		// Mihomo; it is not reported.
		if (known && stale(f, process)) || (!known && socket.UID == f.Daemon.SelfUID) {
			continue
		}
		who := fmt.Sprintf("uid %d 的进程", socket.UID)
		if known {
			who = fmt.Sprintf("%s (pid %d)", process.Comm, socket.PID)
		}
		actions = append(actions, Action{
			ID: fmt.Sprintf("foreign_port:%d", port), Kind: KindForeignPort, Privilege: PrivilegeReport,
			Target:  strconv.Itoa(port),
			Summary: fmt.Sprintf("hx-pxy 的端口 %d 被 %s 占用; 不属于 hx-pxy, 只报告", port, who),
			step:    Step{Op: OpNone},
		})
	}
	return actions
}

var fakeIPRange = netip.MustParsePrefix("198.18.0.0/15")

// detectResolvConf: a fake-ip nameserver is only left over when no TUN
// (ours or another client's) could be answering it.
func detectResolvConf(f Facts) []Action {
	if len(f.TUNLinks) > 0 || f.Daemon.TUNActive {
		return nil
	}
	scanner := bufio.NewScanner(bytes.NewReader(f.ResolvConf))
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 || fields[0] != "nameserver" {
			continue
		}
		addr, err := netip.ParseAddr(fields[1])
		if err != nil || !fakeIPRange.Contains(addr) {
			continue
		}
		return []Action{{
			ID: "resolv_conf:" + addr.String(), Kind: KindResolvConf, Privilege: PrivilegeRoot, Target: "/etc/resolv.conf",
			Summary: fmt.Sprintf("/etc/resolv.conf 的 nameserver 是假 IP %s, 代理退出后 DNS 会断; 需要 root, 请手动处理", addr),
			Manual:  `sudo sed -i '/^nameserver 198\.1[89]\./d' /etc/resolv.conf`,
			step:    Step{Op: OpNone},
		}}
	}
	return nil
}
