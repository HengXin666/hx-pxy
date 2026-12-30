package sysproxy

import (
	"context"
	"fmt"
)

// OwnEnvironmentMarker starts every environment file hx-pxyd writes
// (environmentContents), which marks the file as hx-pxy's own.
const OwnEnvironmentMarker = "# Written by hx-pxyd"

// presentNamed looks a backend up among the present ones; callers hold mu.
func (s *Service) presentNamed(ctx context.Context, name string) (backend, error) {
	for _, candidate := range s.presentBackends(ctx) {
		if candidate.name() == name {
			return candidate, nil
		}
	}
	return nil, fmt.Errorf("no %s proxy backend on this machine", name)
}

// ReadBackend reads one backend's own keys, as WriteBackend takes them back.
/*
体检与修复环境逐个后端查系统代理死端口
.agents/notes/implemented/feature/2026-12-30-proxy-stale-check.md
*/
func (s *Service) ReadBackend(ctx context.Context, name string) (map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	candidate, err := s.presentNamed(ctx, name)
	if err != nil {
		return nil, err
	}
	return candidate.read(ctx)
}

// WriteBackend writes keys ReadBackend returned back.
func (s *Service) WriteBackend(ctx context.Context, name string, values map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readBack = readBack{}
	candidate, err := s.presentNamed(ctx, name)
	if err != nil {
		return err
	}
	return candidate.write(ctx, values)
}

// PointBackend points one backend at a manual proxy at host:port.
func (s *Service) PointBackend(ctx context.Context, name, host string, port int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readBack = readBack{}
	candidate, err := s.presentNamed(ctx, name)
	if err != nil {
		return err
	}
	return candidate.write(ctx, candidate.proxyValues(host, port, s.config.Bypass))
}

// ClearBackend turns one backend's loopback proxy off, as the restore
// record keeps a local proxy (dropLocal); a remote proxy is left alone.
func (s *Service) ClearBackend(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readBack = readBack{}
	candidate, err := s.presentNamed(ctx, name)
	if err != nil {
		return err
	}
	values, err := candidate.read(ctx)
	if err != nil {
		return err
	}
	if _, _, dropped := candidate.dropLocal(values); !dropped {
		return fmt.Errorf("%s proxy is not a local one", name)
	}
	return candidate.write(ctx, values)
}
