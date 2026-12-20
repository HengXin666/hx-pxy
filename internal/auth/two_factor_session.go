package auth

import (
	"context"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// twoFactorSessionTTL bounds a session opened by an API key plus a TOTP code.
// Its two-factor window still lapses after twoFactorVerificationTTL unless an
// open terminal renews it; the absolute bound only caps how long the cookie
// itself stays a valid administrator session.
const twoFactorSessionTTL = 12 * time.Hour

// OpenTwoFactorSession exchanges an API key and a current TOTP code for an
// administrator session whose two-factor window is already open. A desktop
// daemon managing this server holds only its API key and cannot log in; this
// is how it opens the terminal, with the code still checked here.
/*
远程终端: API Key 加远程的 TOTP 换一个已过 2FA 的会话
.agents/notes/implemented/feature/2026-12-20-remote-terminal.md
*/
func (s *Service) OpenTwoFactorSession(ctx context.Context, apiKey, clientKey, code string) (Session, error) {
	if _, err := s.AuthenticateAPIKey(ctx, apiKey); err != nil {
		return Session{}, err
	}
	record, secretValue, err := s.loadTwoFactorSecret(ctx, true)
	if err != nil {
		return Session{}, err
	}
	if !record.Enabled {
		return Session{}, ErrTwoFactorNotEnabled
	}
	limiterKey := "two-factor|" + hashToken(apiKey) + "|" + clientKey
	if !s.twoFactorLimiter.Allow(limiterKey, s.now()) {
		return Session{}, ErrTwoFactorLockedOut
	}
	if !verifyTOTP(secretValue, code, s.now()) {
		s.twoFactorLimiter.RecordFailure(limiterKey, s.now())
		return Session{}, ErrInvalidTwoFactorCode
	}
	s.twoFactorLimiter.Reset(limiterKey)
	account, err := s.repository.GetAdminAccount(ctx)
	if err != nil {
		return Session{}, err
	}
	token, err := randomToken()
	if err != nil {
		return Session{}, err
	}
	csrfToken, err := randomToken()
	if err != nil {
		return Session{}, err
	}
	now := s.now().UTC()
	session := store.AdminSessionRecord{
		TokenHash:       hashToken(token),
		CSRFToken:       csrfToken,
		PasswordVersion: account.PasswordVersion,
		CreatedAt:       now,
		LastUsedAt:      now,
		ExpiresAt:       now.Add(twoFactorSessionTTL),
	}
	if err := s.repository.CreateAdminSession(ctx, session); err != nil {
		return Session{}, err
	}
	if err := s.repository.SetAdminSessionTwoFactorVerifiedAt(ctx, session.TokenHash, &now); err != nil {
		return Session{}, err
	}
	s.logger.Info("two-factor session opened with an api key", "client", clientKey)
	return Session{Token: token, CSRFToken: csrfToken, Username: account.Username, ExpiresAt: session.ExpiresAt, TwoFactorVerifiedAt: &now}, nil
}
