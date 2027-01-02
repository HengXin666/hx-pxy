package clientprofile

import (
	"context"
	"fmt"

	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// SetSwitchCloser hands the service the close path every exit change takes
// (internal/switchclose); cmd/hx-pxyd builds it over the data plane with
// SwitchCloseMode as its mode. Without one nothing is closed.
/*
所有换出口的路径走同一条关闭路径; smart 模式旧成员还通时保留长连接
.agents/notes/implemented/feature/2027-01-02-switch-close-paths.md
*/
func (s *Service) SetSwitchCloser(closer *switchclose.Closer) { s.switchCloser.Store(closer) }

// closeAfterSwitch closes what a group left, so programs reconnect through
// the new member instead of hanging on the old node (#53, #254). The user's
// selection, the automatic pick and a restore to a different member come
// here; the probe group (probe.go) and the IP audit slots do not.
func (s *Service) closeAfterSwitch(ctx context.Context, change switchclose.Switch) {
	s.switchCloser.Load().AfterSwitch(ctx, change)
}

// SwitchCloseMode is the stored switch close mode; a settings read that
// fails reads the default.
func (s *Service) SwitchCloseMode(ctx context.Context) switchclose.Mode {
	settings, err := s.Settings(ctx)
	if err != nil {
		return switchclose.DefaultMode
	}
	return settings.SwitchCloseMode()
}

// SetSwitchClose stores the switch close mode. It changes no data plane
// document, so nothing is applied.
func (s *Service) SetSwitchClose(ctx context.Context, mode switchclose.Mode, expected *uint64) error {
	parsed, err := switchclose.ParseMode(string(mode))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return err
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if settings.SwitchClose == parsed && settings.CloseOnSwitch == (parsed != switchclose.ModeOff) {
		return nil
	}
	settings.SwitchClose, settings.CloseOnSwitch = parsed, parsed != switchclose.ModeOff
	if err := s.saveSettings(ctx, settings); err != nil {
		return err
	}
	s.bump()
	return nil
}

// SetCloseOnSwitch is the boolean form older clients send: false is off,
// true keeps a mode that already closes (all or smart) and turns off into
// the default.
func (s *Service) SetCloseOnSwitch(ctx context.Context, enabled bool, expected *uint64) error {
	mode := switchclose.ModeOff
	if enabled {
		mode = s.SwitchCloseMode(ctx)
		if mode == switchclose.ModeOff {
			mode = switchclose.DefaultMode
		}
	}
	return s.SetSwitchClose(ctx, mode, expected)
}
