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
// and is logged, it never fails /status.
func (s *Service) systemProxyApplied(ctx context.Context, settings Settings) bool {
	if !settings.SystemProxy {
		return false
	}
	applied, err := s.systemProxy.Applied(ctx, "127.0.0.1", settings.Ports.Mixed)
	if err != nil {
		s.logger.Debug("system proxy read-back failed", "component", "sysproxy", "error", err)
		return false
	}
	return applied
}
