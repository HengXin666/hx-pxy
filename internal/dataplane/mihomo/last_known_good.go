package mihomo

import (
	"context"
	"errors"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// degradedLastKnownGood 是 Status.Degraded 的取值: 本进程没有任何配置被接受,
// 数据面跑的是上一次留在磁盘上的 active.yaml。
const degradedLastKnownGood = "last_known_good"

// lastKnownGood 是降级运行的数据面: 它的端点从 active.yaml 读出, 不是本进程编译的。
// 不写进 lastCompiled: 那会让"文档相同"捷径跳过之后真正的 Apply。
type lastKnownGood struct {
	endpoints  []Endpoint
	proxyCount int
	// cause 是让本进程退回降级的那次 Apply 失败, 一直留在 LastError。
	cause error
	// restarts 是看护为它重新拉起的次数, 独立窗口, 用尽就不再拉起。
	restarts []time.Time
}

// activeDocument 是从 active.yaml 读出的、判断就绪需要的部分。
type activeDocument struct {
	Listeners []struct {
		BindAddress string `yaml:"listen"`
		Port        int    `yaml:"port"`
	} `yaml:"listeners"`
	MixedPort int              `yaml:"mixed-port"`
	SocksPort int              `yaml:"socks-port"`
	HTTPPort  int              `yaml:"port"`
	AllowLAN  bool             `yaml:"allow-lan"`
	Proxies   []map[string]any `yaml:"proxies"`
}

// readActiveDocument 解析一份 active.yaml。topLevel 为真时把客户端层写的顶层端口
// (mixed-port / socks-port / port) 也算进端点, 绑定地址与 applyClientOverrides 一致。
func readActiveDocument(path string, topLevel bool) ([]Endpoint, int, error) {
	contents, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	var document activeDocument
	if err := yaml.Unmarshal(contents, &document); err != nil {
		return nil, 0, err
	}
	endpoints := make([]Endpoint, 0, len(document.Listeners)+3)
	for _, listener := range document.Listeners {
		endpoints = append(endpoints, Endpoint{BindAddress: listener.BindAddress, Port: listener.Port})
	}
	if topLevel {
		bindAddress := "127.0.0.1"
		if document.AllowLAN {
			bindAddress = "0.0.0.0"
		}
		// The IDs are applyClientOverrides' own, so the status reads the
		// client ports a last-known-good document serves like an applied one.
		for _, port := range []struct {
			id, kind string
			value    int
		}{{"client-mixed", "mixed", document.MixedPort}, {"client-socks", "socks", document.SocksPort}, {"client-http", "http", document.HTTPPort}} {
			if port.value > 0 && port.value <= 65535 {
				endpoints = append(endpoints, Endpoint{ID: port.id, Name: "client " + port.kind, Kind: port.kind,
					BindAddress: bindAddress, Port: port.value})
			}
		}
	}
	return endpoints, len(document.Proxies), nil
}

// fallBackLocked 在 Apply 失败后运行: 本进程没有被接受的配置、也没有数据面在跑时,
// 用磁盘上上一次的 active.yaml 先把数据面拉起来 (issue #51 R7)。已经在降级运行时,
// 只保证降级的 Mihomo 仍在服务。cause 是 Apply 的原始错误, 留在 LastError。
func (m *Manager) fallBackLocked(ctx context.Context, cause error) {
	if m.status.Degraded != "" {
		if m.isRunningLocked() {
			m.markDegradedLocked(cause)
			return
		}
		m.startLastKnownGoodLocked(ctx, cause)
		return
	}
	if m.externalProcess || m.isRunningLocked() || m.lastCompiled.YAML != nil || !m.available || !fileExists(m.activePath) {
		return
	}
	m.startLastKnownGoodLocked(ctx, cause)
}

// startLastKnownGoodLocked 校验并拉起 active.yaml; 失败时数据面保持停止, 状态仍是
// Apply 的失败。
func (m *Manager) startLastKnownGoodLocked(ctx context.Context, cause error) bool {
	endpoints, proxyCount, err := readActiveDocument(m.activePath, true)
	if err != nil {
		m.logger.Error("last known good Mihomo config unreadable", "component", "dataplane", "error", err)
		return m.lastKnownGoodFailedLocked(cause)
	}
	if err := m.validateLocked(ctx, m.activePath); err != nil {
		m.logger.Error("last known good Mihomo config rejected", "component", "dataplane", "error", err)
		return m.lastKnownGoodFailedLocked(cause)
	}
	if m.process != nil {
		_ = m.stopLocked(ctx)
	}
	if err := m.startLocked(m.activePath); err != nil {
		m.logger.Error("start last known good Mihomo config failed", "component", "dataplane", "error", err)
		return m.lastKnownGoodFailedLocked(cause)
	}
	// 1: 我们写的文档总带控制 socket, 就绪也要求它能连上。
	if err := m.waitReadyLocked(ctx, endpoints, 1); err != nil {
		_ = m.stopLocked(context.Background())
		m.logger.Error("last known good Mihomo config did not become ready", "component", "dataplane", "error", err)
		return m.lastKnownGoodFailedLocked(cause)
	}
	m.lkg.endpoints = endpoints
	m.lkg.proxyCount = proxyCount
	m.lkg.cause = cause
	m.markDegradedLocked(cause)
	m.logger.Warn("Apply failed; serving the last known good Mihomo config until it succeeds",
		"component", "dataplane", "config", m.activePath, "pid", m.status.PID, "error", cause)
	return true
}

// lastKnownGoodFailedLocked 记下兜底也没拉起来: 没有数据面, Degraded 清空。
func (m *Manager) lastKnownGoodFailedLocked(cause error) bool {
	m.status.Degraded = ""
	m.status.Running = false
	m.status.State = "failed"
	m.status.LastError = cause.Error()
	m.status.ListenerCount = 0
	m.status.ProxyCount = 0
	m.status.ActiveListeners = nil
	m.lkg = lastKnownGood{restarts: m.lkg.restarts}
	return false
}

func (m *Manager) markDegradedLocked(cause error) {
	m.status.Degraded = degradedLastKnownGood
	m.status.Running = true
	m.status.State = "running"
	if m.process != nil {
		m.status.PID = m.process.pid
	}
	m.status.ListenerCount = len(m.lkg.endpoints)
	m.status.ProxyCount = m.lkg.proxyCount
	m.status.ActiveListeners = append([]Endpoint(nil), m.lkg.endpoints...)
	if cause != nil {
		m.status.LastError = cause.Error()
	}
}

// clearDegradedLocked 在任何一次成功的 Apply 后运行: 真正的配置已经接手。
func (m *Manager) clearDegradedLocked() {
	if m.status.Degraded == "" {
		return
	}
	m.status.Degraded = ""
	m.lkg = lastKnownGood{}
	m.logger.Info("Mihomo config applied; leaving last known good mode", "component", "dataplane", "pid", m.status.PID)
}

// superviseDegradedLocked 是降级运行时的一轮看护: 先保证降级的 Mihomo 在服务
// (挂了就从 active.yaml 重新拉起, 独立窗口计数), 再在熔断允许时重做完整 Apply。
// Apply 重试计入主熔断窗口, 用尽后不再试, 窗口滑过后恢复, 所以有界。
func (m *Manager) superviseDegradedLocked(ctx context.Context) {
	if !m.isRunningLocked() || !m.lastKnownGoodServedLocked() {
		cause := m.lkg.cause
		if cause == nil {
			cause = errors.New(m.status.LastError)
		}
		m.lkg.restarts = keepWithinWindow(m.lkg.restarts)
		if len(m.lkg.restarts) >= supervisorMaxRestarts {
			// 用尽: 不再假装降级在跑, 交回"没有被接受的配置"那条路 (受主熔断约束)。
			m.lastKnownGoodFailedLocked(cause)
			return
		}
		m.lkg.restarts = append(m.lkg.restarts, time.Now())
		m.logger.Warn("last known good Mihomo is down; restarting it", "component", "dataplane")
		if !m.startLastKnownGoodLocked(ctx, cause) {
			return
		}
	}
	if m.sup != nil && len(keepWithinWindow(m.sup.restarts)) >= supervisorMaxRestarts {
		return
	}
	m.retryApplyLocked(ctx)
}

func (m *Manager) lastKnownGoodServedLocked() bool {
	for _, endpoint := range m.lkg.endpoints {
		if !m.endpointServedLocked(endpoint.BindAddress, endpoint.Port) {
			return false
		}
	}
	return true
}
