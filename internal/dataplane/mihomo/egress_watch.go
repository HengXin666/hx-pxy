package mihomo

import (
	"context"
	"strings"
	"time"
)

// EgressWatchInterval is how often RunEgressWatch re-resolves the egress spec
const EgressWatchInterval = 10 * time.Second

// egressWatchState is what RunEgressWatch follows: the operator's egress spec
// ("auto", an interface name, or off) and the test seams; it is owned by the
// RunEgressWatch goroutine; only egressInterface and the compiler field it
// mirrors are shared, under Manager.mu
type egressWatchState struct {
	spec    string
	resolve func(string) (string, error)
	apply   func(context.Context) error
	failing bool
}

// WithEgressSpec records the spec the startup egress interface was resolved
// from, so RunEgressWatch can follow the host after startup
/*
受管 Mihomo 出口网卡在启动后持续跟随宿主机
.agents/notes/implemented/bug-fix/2026-12-18-egress-follows-host-after-startup.md
*/
func WithEgressSpec(spec string) ManagerOption {
	return func(manager *Manager) error {
		manager.egress.spec = strings.TrimSpace(spec)
		return nil
	}
}

// egressSpecFollowed reports whether a spec can change after startup; off
// binds nothing for the whole run; an empty spec never passes config
// validation
func egressSpecFollowed(spec string) bool {
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case "", "off", "none", "disabled":
		return false
	}
	return true
}

// RunEgressWatch re-resolves the egress spec every EgressWatchInterval and
// re-applies the data plane when the interface to bind changes; it covers a
// host TUN that comes up after the control plane (the boot race), a TUN that
// goes away, and a default route that moves to another interface; it blocks
// until ctx ends even when there is nothing to follow, because the caller
// treats an early return of a background task as a shutdown request
func (m *Manager) RunEgressWatch(ctx context.Context) error {
	if !egressSpecFollowed(m.egress.spec) {
		<-ctx.Done()
		return nil
	}
	ticker := time.NewTicker(EgressWatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			m.followEgress(ctx)
		}
	}
}

// followEgress is one watch step; a failed resolve keeps the current binding
// (logged once per failure streak); a failed apply restores the recorded
// binding so the next step tries again
func (m *Manager) followEgress(ctx context.Context) {
	resolve := m.egress.resolve
	if resolve == nil {
		resolve = ResolveEgressInterface
	}
	want, err := resolve(m.egress.spec)
	if err != nil {
		if !m.egress.failing {
			m.logger.Warn("egress re-resolve failed; keeping current binding", "component", "dataplane", "spec", m.egress.spec, "error", err)
		}
		m.egress.failing = true
		return
	}
	if m.egress.failing {
		m.logger.Info("egress re-resolve recovered", "component", "dataplane", "spec", m.egress.spec)
		m.egress.failing = false
	}

	m.mu.Lock()
	current := m.egressInterface
	if want == current {
		m.mu.Unlock()
		return
	}
	m.egressInterface = want
	m.compiler.setEgressInterface(want)
	m.mu.Unlock()

	apply := m.egress.apply
	if apply == nil {
		apply = m.Apply
	}
	if err := apply(ctx); err != nil {
		m.mu.Lock()
		if m.egressInterface == want {
			m.egressInterface = current
			m.compiler.setEgressInterface(current)
		}
		m.mu.Unlock()
		m.logger.Warn("re-apply after egress change failed; will retry", "component", "dataplane", "from", current, "to", want, "error", err)
		return
	}
	m.logger.Info("egress interface changed; data plane re-applied", "component", "dataplane", "from", current, "to", want)
}
