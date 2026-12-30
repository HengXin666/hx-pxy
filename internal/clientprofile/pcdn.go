package clientprofile

import "context"

// SetBlockPCDN turns the built-in PCDN block on or off and applies at once,
// in either role: the data plane compiler rejects the list before every
// profile rule (dataplane/mihomo/compiler_client_pcdn.go).
/*
屏蔽 PCDN 开关: 存进设置并立即应用, 默认开
.agents/notes/implemented/feature/2026-12-30-client-block-pcdn.md
*/
func (s *Service) SetBlockPCDN(ctx context.Context, enabled bool, expected *uint64) error {
	return s.updateSettings(ctx, expected, func(settings *Settings) error {
		settings.BlockPCDN = enabled
		return nil
	})
}
