package clientprofile

import "context"

// ModeNoticeLeftGlobal is Status.ModeNotice after Startup moved the mode
// from global to rule.
const ModeNoticeLeftGlobal = "left_global"

/*
leaveUnchosenGlobal moves a stored global mode that no SetMode chose back to
rule, once, before the first apply. Global sends mainland sites through the
proxy too (and with GLOBAL on DIRECT, nothing at all), so an install that
landed there without a choice (the owner's database did, and he had to find
and click 规则) is quietly worse than the default. ModeNotice tells the user
what changed; picking any mode, global included, records the choice, and a
chosen global is never moved again.
没人选过的全局模式启动时改回规则, 一次, 并告诉用户
.agents/notes/implemented/feature/2026-12-30-personal-onboarding.md
*/
func (s *Service) leaveUnchosenGlobal(ctx context.Context) {
	settings, err := s.Settings(ctx)
	if err != nil || settings.Mode != ModeGlobal || settings.ModeChosen {
		return
	}
	// before the first apply, like resolveRole: stored, not applied
	settings.Mode, settings.ModeNotice = ModeRule, ModeNoticeLeftGlobal
	if err := s.saveSettings(ctx, settings); err != nil {
		s.logger.Warn("move unchosen global mode failed", "component", "clientprofile", "error", err)
		return
	}
	s.logger.Info("mode moved from an unchosen global to rule", "component", "clientprofile")
}
