package clientprofile

import "context"

// SetRouteGoogleAI turns the built-in Google AI route on or off and applies
// at once, in either role: the data plane compiler sends the list to the
// Gemini class's exits before every profile rule
// (dataplane/mihomo/compiler_client_google_ai.go).
/*
Google AI 分流开关: 存进设置并立即应用, 默认开
.agents/notes/implemented/feature/2027-01-01-google-ai-route.md
*/
func (s *Service) SetRouteGoogleAI(ctx context.Context, enabled bool, expected *uint64) error {
	return s.updateSettings(ctx, expected, func(settings *Settings) error {
		settings.RouteGoogleAI = enabled
		return nil
	})
}
