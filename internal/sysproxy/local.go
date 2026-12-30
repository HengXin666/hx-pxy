package sysproxy

import (
	"context"
	"fmt"
	"maps"
	"strconv"
)

// LocalProxyPort reports the loopback port the desktop's proxy keys point
// at while the proxy is on (KDE ProxyType 1, GNOME mode 'manual').
/*
一键修复环境: 预览后带备份清理代理残留, 可撤销
.agents/notes/implemented/feature/2026-12-29-env-repair.md
*/
func LocalProxyPort(desktop string, values map[string]string) (int, bool) {
	switch desktop {
	case DesktopKDE:
		if values["ProxyType"] != "1" {
			return 0, false
		}
		for _, key := range []string{"httpProxy", "httpsProxy", "socksProxy"} {
			if host, port, ok := parseKDEProxy(values[key]); ok && port > 0 && isLoopbackHost(host) {
				return port, true
			}
		}
	case DesktopGNOME:
		if values[gnomeModeKey] != "'manual'" {
			return 0, false
		}
		for _, pair := range gnomeHostPortKeys {
			host := gvariantText(values[pair[0]])
			port, err := strconv.Atoi(gvariantText(values[pair[1]]))
			if err == nil && port > 0 && host != "" && isLoopbackHost(host) {
				return port, true
			}
		}
	}
	return 0, false
}

// ProxyOff is values with a loopback proxy turned off, as the restore
// record keeps it (dropLocal); other values come back unchanged.
func ProxyOff(desktop string, values map[string]string) map[string]string {
	off := maps.Clone(values)
	switch desktop {
	case DesktopKDE:
		dropLocalKDE(off)
	case DesktopGNOME:
		dropLocalGNOME(off)
	}
	return off
}

// desktopBackend is the backend that holds a desktop's own proxy keys.
func desktopBackend(desktop string) string {
	switch desktop {
	case DesktopKDE:
		return BackendKDE
	case DesktopGNOME:
		return BackendGSettings
	}
	return ""
}

// ReadDesktop reads the desktop's proxy keys; the env desktop has none.
func (s *Service) ReadDesktop(ctx context.Context) (string, map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	name := desktopBackend(s.desktop)
	if name == "" {
		return s.desktop, nil, nil
	}
	values, err := s.backendNamed(name).read(ctx)
	return s.desktop, values, err
}

// WriteDesktop writes keys ReadDesktop returned (or ProxyOff made) back.
func (s *Service) WriteDesktop(ctx context.Context, desktop string, values map[string]string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.readBack = readBack{}
	if desktop != s.desktop {
		return fmt.Errorf("desktop proxy was read on %s, now %s", desktop, s.desktop)
	}
	name := desktopBackend(s.desktop)
	if name == "" {
		return nil
	}
	return s.backendNamed(name).write(ctx, values)
}
