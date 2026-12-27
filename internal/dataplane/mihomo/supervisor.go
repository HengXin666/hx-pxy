package mihomo

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Supervisor 负责维护 Mihomo 数据面的可用性。
//
// ## 为什么需要它
// Manager 只在被调用 (Apply/Status) 时才顺带检查进程是否还活着
// (refreshProcessLocked), 进程退出后 status.State 变成 "failed" 就**没人再拉起**。
// 实测后果: mihomo 退出后 7890 端口无人监听, 而控制面仍然健康,
// 于是"代理看起来在跑"但所有走代理的请求全部失败 —— 故障被静默吞掉。
//
// ## 判据 (可观测)
// 拉起的判据不是"进程句柄为空", 而是**监听端口真的在听**:
// 进程在但端口没起 (配置错误/端口占用) 同样是故障, 必须一并处理。
//
// ## 熔断
// 崩溃循环必须停下来 —— 连续 supervisorMaxRestarts 次拉起后仍不可用则放弃,
// 把原因写进 status.LastError 交给人看, 不做无界重试 (AGENTS.md §5)。

const (
	supervisorDefaultInterval = 15 * time.Second
	supervisorMaxRestarts     = 5
	supervisorRestartWindow   = 10 * time.Minute
	supervisorTrippedPrefix   = "supervisor tripped"
)

// supervisor 是看护循环的运行态。所有者是 Manager, 生命周期随 ctx。
type supervisor struct {
	interval time.Duration
	restarts []time.Time
	// tunRetries 是为让出或恢复客户端 TUN 重做的 Apply (reconcileWithheldTUNLocked)。
	tunRetries []time.Time
	// portRetries 是被占端口空出后为回到配置端口重做的 Apply。
	portRetries []time.Time
	cancel      context.CancelFunc
	supervisorDone
}

type supervisorDone struct {
	done chan struct{}
}

// StartSupervisor 启动数据面看护。重复调用是幂等的: 已在跑则直接返回。
//
// ctx 取消 (或 Manager.Close) 后循环退出, 不会泄漏 goroutine。
/*
Mihomo 数据面由控制面自己看护 (进程退出自动拉起)
.agents/notes/implemented/feature/2026-10-11-mihomo-data-plane-supervisor.md
*/
func (m *Manager) StartSupervisor(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = supervisorDefaultInterval
	}
	m.mu.Lock()
	if m.sup != nil {
		m.unlock()
		return
	}
	runCtx, cancel := context.WithCancel(ctx)
	m.sup = &supervisor{interval: interval, cancel: cancel}
	m.sup.done = make(chan struct{})
	m.unlock()

	go func() {
		defer close(m.sup.done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-ticker.C:
				m.superviseOnce(runCtx)
			}
		}
	}()
	m.logger.Info("Mihomo supervisor started", "interval", interval.String())
}

// superviseOnce 检查一次并在需要时拉起; 数据面有无服务的变化在解锁后报告。
func (m *Manager) superviseOnce(ctx context.Context) {
	m.mu.Lock()
	m.superviseLocked(ctx)
	m.unlock()
	m.notifyServing()
}

func (m *Manager) superviseLocked(ctx context.Context) {
	if m.externalProcess {
		return // 外部/systemd 管的数据面不由本进程负责
	}
	m.refreshProcessLocked()
	// 排空中的旧 Mihomo (#93): 过了截止时间就停。
	m.reapDrainingLocked(time.Now(), false)
	m.rotateLogLocked()
	// 降级跑着上一次的 active.yaml: 看住它, 并继续重试完整 Apply。
	// 必须在下面 lastCompiled.YAML == nil 的分支之前, 否则降级的进程没人管。
	if m.status.Degraded != "" {
		m.superviseDegradedLocked(ctx)
		return
	}
	// 还没有任何配置被 Apply 接受过: active.yaml 若存在也是上一次运行留下的,
	// 拉起它既不对也没人会标记 Running。上次 Apply 失败 (比如端口被别的程序占着)
	// 就重做完整 Apply, 冲突消失后编译出的配置连同客户端层一起生效。
	if m.lastCompiled.YAML == nil {
		if m.status.State == "failed" && m.available && !m.trippedLocked() {
			m.retryApplyLocked(ctx)
		}
		return
	}
	// 上次 Apply 让出的端口空出来了: 重做一次 Apply, 端口回到配置值。
	// 放在 idle 判断之前: 让出唯一的监听器也会让文档变成 idle。
	if m.restoreConflictedPortsLocked(ctx) {
		return
	}
	// The accepted document serves nothing, so Mihomo was stopped on purpose;
	// active.yaml still holds the document before it.
	if m.lastCompiled.idle() {
		return
	}
	// An adopted Mihomo running an outdated binary is replaced once drained.
	replace := m.drainedLocked(ctx)
	if !replace && m.isRunningLocked() && m.listenersReadyLocked() {
		m.markServingLocked()
		m.reconcileWithheldTUNLocked(ctx)
		return
	}
	if !replace && m.trippedLocked() {
		return
	}
	config := m.status.ActiveConfig
	if _, err := os.Stat(config); err != nil {
		m.status.LastError = "supervisor: active config unreadable: " + err.Error()
		m.logger.Error("Supervisor cannot restart Mihomo", "config", config, "error", err)
		return
	}
	if m.process != nil {
		if err := m.stopLocked(ctx); err != nil {
			m.logger.Warn("Supervisor stop before restart failed", "error", err)
		}
	}
	// 端口在别的进程手里: 原样重启只会让 Mihomo 起来却没拿到端口,
	// 重做完整 Apply, 由它让出或挪走被占端口。
	if m.foreignHeldLocked() {
		m.logger.Warn("Mihomo port is held by another process; applying again instead of restarting")
		m.retryApplyLocked(ctx)
		return
	}
	if replace {
		m.logger.Info("Mihomo drained; restarting it on the updated binary", "config", config)
	} else {
		m.logger.Warn("Mihomo data plane is down; restarting", "config", config)
		m.countRestartLocked()
	}
	if err := m.startLocked(config); err != nil {
		m.status.LastError = "supervisor restart: " + err.Error()
		m.logger.Error("Supervisor failed to restart Mihomo", "error", err)
		return
	}
	compiled := m.lastCompiled
	if err := m.waitReadyLocked(ctx, compiled.Endpoints, compiled.ProxyCount, compiled.TUNDevice); err != nil {
		m.status.LastError = "supervisor restart: " + err.Error()
		m.logger.Error("Mihomo restarted by supervisor but is not ready", "pid", m.status.PID, "error", err)
		return
	}
	m.markServingLocked()
}

// retryApplyLocked 重做一次完整 Apply, 计入熔断窗口。
func (m *Manager) retryApplyLocked(ctx context.Context) {
	m.countRestartLocked()
	if err := m.applyLocked(ctx); err != nil {
		m.logger.Warn("Supervisor Apply retry failed", "error", err)
		return
	}
	m.logger.Info("Mihomo applied by supervisor", "pid", m.status.PID)
}

// reconcileWithheldTUNLocked 让被接受的文档里客户端 TUN 的有无跟上 tunBlocker 的现状, 两个方向:
//   - 让出 → 恢复: 让出的原因消失 (foreign_tun 是外来 TUN 如 Clash Verge 的 Mihomo 消失,
//     no_capability 是 Mihomo 重新拿到 CAP_NET_ADMIN, 用户对更新后的二进制重跑了 setcap)。
//   - 在跑 → 让出 (#51 R4): 客户端 TUN 起来之后外来 TUN 才出现, 它的 ip rule (Verge 是 9000)
//     排在我们 (9100) 前面接走整机流量。重做 Apply, 编译让出 TUN 并报 foreign_tun;
//     外来 TUN 消失后上一条把 TUN 带回来。在跑的 TUN 已有能力, 不看 no_capability。
//   - 客户端 TUN 关着时外来 TUN 出现或消失: 重做 Apply, 让文档的共存方式 (不绑出口网卡, DNS 不用
//     fake-ip) 跟上现状 (compiler_client_coexist.go)。
//
// 失败时 Apply 已回滚到在跑的文档; 两个方向共用 tunRetries 独立窗口, 用尽也不熔断数据面,
// 只是不再试, 所以回滚后条件仍成立也不会无界循环。
func (m *Manager) reconcileWithheldTUNLocked(ctx context.Context) {
	compiled := m.lastCompiled
	blocker := m.compiler.tunBlocker()
	restore := compiled.TUNWithheld != "" && blocker == ""
	withhold := compiled.ClientTUN && compiled.TUNWithheld == "" && blocker == clientprofile.TUNReasonForeignTUN
	coexist := !restore && !withhold && m.coexistStaleLocked()
	if !restore && !withhold && !coexist {
		return
	}
	if m.sup != nil {
		m.sup.tunRetries = keepWithinWindow(m.sup.tunRetries)
		if len(m.sup.tunRetries) >= supervisorMaxRestarts {
			return
		}
		m.sup.tunRetries = append(m.sup.tunRetries, time.Now())
	}
	switch {
	case coexist:
		m.logger.Info("A foreign TUN came up or went away; applying again to switch how Mihomo coexists with it",
			"foreign", m.compiler.foreignTUNs(), "coexisting", compiled.Coexist.active())
	case restore:
		m.logger.Info("The client TUN can come up again; applying to bring it back", "withheld", compiled.TUNWithheld)
	default:
		m.logger.Warn("A foreign TUN came up after the client TUN; applying again to withhold ours",
			"foreign", m.compiler.foreignTUNs())
	}
	if err := m.applyLocked(ctx); err != nil {
		m.logger.Warn("Supervisor TUN reconcile failed", "error", err)
	}
}

// recordTUNWithheldLocked 记下被接受的文档为何让出客户端 TUN; 因缺 CAP_NET_ADMIN
// 让出时只在刚开始让出那次打一条 warn。
func (m *Manager) recordTUNWithheldLocked(reason string) {
	if reason == clientprofile.TUNReasonNoCapability && m.status.TUNWithheld != reason {
		m.logger.Warn("Mihomo lacks CAP_NET_ADMIN; running without the client TUN until it is granted again",
			"binary", m.binary)
	}
	m.status.TUNWithheld = reason
}

// restoreConflictedPortsLocked 在被占端口空出后重做一次 Apply。只在端口确实
// 空出时才做, 重试计入独立窗口: 用尽也不熔断数据面, 只是不再试。
func (m *Manager) restoreConflictedPortsLocked(ctx context.Context) bool {
	if len(m.status.Conflicts) == 0 || !m.conflictFreedLocked() {
		return false
	}
	if m.sup != nil {
		m.sup.portRetries = keepWithinWindow(m.sup.portRetries)
		if len(m.sup.portRetries) >= supervisorMaxRestarts {
			return false
		}
		m.sup.portRetries = append(m.sup.portRetries, time.Now())
	}
	m.logger.Info("A port held by another process is free; applying again to take it back")
	if err := m.applyLocked(ctx); err != nil {
		m.logger.Warn("Supervisor port restore failed", "error", err)
	}
	return true
}

// markServingLocked 把在跑且端口在听的数据面记为 running。
func (m *Manager) markServingLocked() {
	if m.status.Running && m.status.State == "running" {
		return
	}
	m.status.Running = true
	m.status.State = "running"
	m.status.LastError = ""
	m.logger.Info("Mihomo data plane is serving", "pid", m.status.PID)
}

func (m *Manager) countRestartLocked() {
	if m.sup != nil {
		m.sup.restarts = append(m.sup.restarts, time.Now())
	}
}

// listenersReadyLocked 判"端口真的在听" —— 进程在但没监听等同故障。
// 有本机 Mihomo 时还要求监听的 socket 属于它: 别的进程占着同一端口时拨号也能通。
func (m *Manager) listenersReadyLocked() bool {
	ports := m.currentManagedPortsLocked()
	if len(ports) == 0 {
		// 还没编译出监听器 (首次 Apply 前): 不判故障, 避免误重启。
		return true
	}
	pid := m.ownedPIDLocked()
	for port := range ports {
		if pid > 0 && !portOwnedBy(pid, port) || pid == 0 && !portListening(port) {
			return false
		}
	}
	return true
}

// trippedLocked 熔断判据: 窗口内重启次数达上限则不再重试。
func (m *Manager) trippedLocked() bool {
	if m.sup == nil {
		return false
	}
	kept := keepWithinWindow(m.sup.restarts)
	m.sup.restarts = kept
	if len(kept) >= supervisorMaxRestarts {
		m.status.State = "failed"
		if !strings.HasPrefix(m.status.LastError, supervisorTrippedPrefix) {
			// 保留最后一次失败的原因, 只在刚熔断时记一次。
			m.status.LastError = fmt.Sprintf(
				"%s: %d restarts within %s; refusing to restart further; last error: %s",
				supervisorTrippedPrefix, len(kept), supervisorRestartWindow, m.status.LastError)
			m.logger.Error("Mihomo supervisor tripped; manual intervention required",
				"restarts", len(kept), "window", supervisorRestartWindow.String())
		}
		return true
	}
	return false
}

// keepWithinWindow 丢掉熔断窗口之外的尝试时间。
func keepWithinWindow(attempts []time.Time) []time.Time {
	cutoff := time.Now().Add(-supervisorRestartWindow)
	kept := attempts[:0]
	for _, t := range attempts {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	return kept
}

// StopSupervisor 停止看护。Close 会调用它; 单独暴露便于测试与优雅退出。
func (m *Manager) StopSupervisor() {
	m.mu.Lock()
	sup := m.sup
	m.sup = nil
	m.unlock()
	if sup == nil {
		return
	}
	sup.cancel()
	select {
	case <-sup.done:
	case <-time.After(3 * time.Second):
	}
}

// portListening 判本机是否在监听该 TCP 端口。
//
// 用标准库拨号而不是读 /proc: 后者在容器/跨命名空间下会失真,
// 而"能不能连上"正是我们要保证的事 (与 externalSocketReadyLocked 同思路)。
func portListening(port int) bool {
	if port <= 0 || port > 65535 {
		return false
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

var errSupervisorNotRunning = errors.New("supervisor not running")
