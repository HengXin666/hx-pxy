package clientprofile

import "context"

/*
R13: /status 报事实, 不只报开关 (tun.active, systemProxy.applied)
docs/RELIABILITY.md R13
*/

// tunActive turns the switch and the data plane's TUN fact into
// tun.active and tun.activeReason. A TUN switched off reports false and no
// reason; so does a service without a data plane wired.
func tunActive(enabled, wired bool, dataplane DataplaneStatus) (bool, string) {
	switch {
	case !enabled || !wired:
		return false, ""
	case !dataplane.Running:
		return false, TUNActiveDataplaneNotRunning
	case dataplane.TUN.Withheld || !dataplane.TUN.InDocument:
		return false, TUNActiveWithheld
	case !dataplane.TUN.DeviceUp:
		return false, TUNActiveDeviceDown
	}
	return true, ""
}

// systemProxyApplied reads back the desktop proxy only while the switch is
// on; a failed read-back reports false (not applied as far as we can tell)
// and is logged, it never fails /status. Applied means every proxy backend
// on the machine points at the served port, not only the desktop's own.
/*
系统代理通用后端: 写入并还原本机存在的全部后端
.agents/notes/implemented/bug-fix/2026-12-30-sysproxy-all-backends.md
*/
func (s *Service) systemProxyApplied(ctx context.Context, settings Settings) bool {
	if !settings.SystemProxy {
		return false
	}
	applied, err := s.systemProxy.Applied(ctx, "127.0.0.1", s.servedMixedPort(settings))
	if err != nil {
		s.logger.Debug("system proxy read-back failed", "component", "sysproxy", "error", err)
		return false
	}
	return applied
}

// servedMixedPort is the mixed port the running data plane serves: the
// stored one, or the port it moved to when another process (a Clash Verge
// beside us) held the stored one. While nothing runs, or when the running
// document left the port out, it is the stored one. The system proxy, its
// read-back and the diagnosis go to this port, so they never point the
// desktop at the other program's listener.
/*
状态与系统代理用数据面实际在听的端口, 与别的 TUN 共存
.agents/notes/implemented/bug-fix/2026-12-28-coexist-foreign-tun.md
*/
func (s *Service) servedMixedPort(settings Settings) int {
	if s.dataplane != nil {
		if bound := s.dataplane.ClientStatus().Ports; bound.Known && bound.Mixed > 0 {
			return bound.Mixed
		}
	}
	return settings.Ports.Mixed
}
