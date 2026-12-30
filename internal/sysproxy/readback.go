package sysproxy

import (
	"context"
	"errors"
	"time"
)

/*
R13: /status 报事实, 不只报开关 (systemProxy.applied)
docs/RELIABILITY.md R13
*/

// readBackTTL bounds how often the read-back shells out: KDE is five
// kreadconfig6 processes and GSettings eight gsettings processes, and
// /status is polled. Five seconds is short enough that a change made in the
// desktop's own settings shows up on the next refresh a person would make.
// Enable and Disable drop the cached answer.
const readBackTTL = 5 * time.Second

type readBack struct {
	at     time.Time
	values []BackendValue
}

// Applied reports whether every backend present on this machine points at
// host:port (BackendValue.PointsAt): one backend left on another port, such
// as GSettings still at an old hx-pxy port on KDE, is a desktop where some
// programs have no network. A failed read is an error and is not cached.
func (s *Service) Applied(ctx context.Context, host string, port int) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	values := s.readAll(ctx)
	applied := len(values) > 0
	for _, value := range values {
		if value.Error != "" {
			s.readBack = readBack{}
			return false, errors.New(value.Name + ": " + value.Error)
		}
		applied = applied && value.PointsAt(host, port)
	}
	return applied, nil
}
