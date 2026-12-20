package mihomo

import "sync"

// servingNotifier 把"数据面有没有在服务"的变化报告给调用方 (cmd/hx-pxyd 用它让
// 桌面系统代理不指向一个没人听的端口, issue #51 R7)。
type servingNotifier struct {
	hook func(serving bool)
	// mu 串行化报告, 保证调用方收到的顺序就是变化的顺序。锁序: mu 先于 Manager.mu,
	// 且只在不持有 Manager.mu 时获取。
	mu sync.Mutex
	// applied: 第一次 Apply 之前不报告, 那时"没在服务"只是还没开始。受 Manager.mu 保护。
	applied bool
	// stopped 是上一次报告的"不在服务"; 起点视为在服务, 因为调用方启动时已按存储的
	// 开关对齐过桌面代理。受 Manager.mu 保护。
	stopped bool
}

// WithServingHook 设置数据面服务状态变化的回调: 从有数据面到没有时 hook(false),
// 恢复时 hook(true), 只在变化时调用。它在 Apply 与每轮看护之后、Manager 的锁之外
// 调用, 但调用期间持有报告锁: hook 必须很快返回, 且不得同步调用 Apply、Status
// 等 Manager 方法 (应把工作交给自己的 goroutine)。
func WithServingHook(hook func(serving bool)) ManagerOption {
	return func(manager *Manager) error {
		manager.serving.hook = hook
		return nil
	}
}

// notifyServing 在不持有 m.mu 时调用。
func (m *Manager) notifyServing() {
	if m.serving.hook == nil {
		return
	}
	m.serving.mu.Lock()
	defer m.serving.mu.Unlock()
	m.mu.Lock()
	if !m.serving.applied {
		m.mu.Unlock()
		return
	}
	stopped := !m.status.Running
	changed := stopped != m.serving.stopped
	m.serving.stopped = stopped
	m.mu.Unlock()
	if changed {
		m.serving.hook(!stopped)
	}
}
