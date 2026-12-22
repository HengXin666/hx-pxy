package mihomo

import (
	"context"
	"errors"
	"time"
)

// restartBinaryUpdated is Status.PendingRestart while an adopted Mihomo runs
// another binary than the one this hx-pxyd starts.
const restartBinaryUpdated = "binary_updated"

const defaultDrainTimeout = 10 * time.Minute

// drainState is a pending replacement of the adopted Mihomo. Mihomo cannot
// hand its listeners or its TUN to a successor, so the new binary starts only
// once the old one carries no connection, or when the timeout runs out.
type drainState struct {
	reason  string
	since   time.Time
	timeout time.Duration
}

func (d *drainState) begin(reason string, now time.Time) {
	d.reason = reason
	d.since = now
}

// WithDrainTimeout bounds how long an adopted Mihomo running an outdated
// binary keeps serving its connections before it is replaced anyway.
func WithDrainTimeout(timeout time.Duration) ManagerOption {
	return func(manager *Manager) error {
		if timeout < 0 {
			return errors.New("mihomo drain timeout must not be negative")
		}
		manager.drain.timeout = timeout
		return nil
	}
}

// drainedLocked reports whether the adopted Mihomo should be replaced now:
// it carries no connection, or the drain timeout passed.
func (m *Manager) drainedLocked(ctx context.Context) bool {
	if m.drain.reason == "" || !m.process.isAdopted() {
		return false
	}
	if waited := time.Since(m.drain.since); waited >= m.drain.timeout {
		count, _ := m.activeConnectionCount(ctx)
		m.logger.Warn("Mihomo drain timed out; replacing it with connections open",
			"pid", m.process.pid, "connections", count, "waited", waited.String())
		return true
	}
	count, err := m.activeConnectionCount(ctx)
	if err != nil {
		m.logger.Warn("count Mihomo connections for drain failed", "error", err)
		return false
	}
	return count == 0
}

// activeConnectionCount is the length of GET /connections.
func (m *Manager) activeConnectionCount(ctx context.Context) (int, error) {
	var body struct {
		Connections []struct{} `json:"connections"`
	}
	callCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := controllerGet(callCtx, m.controllerClient(m.controllerSocket, 5*time.Second), "/connections", &body); err != nil {
		return 0, err
	}
	return len(body.Connections), nil
}
