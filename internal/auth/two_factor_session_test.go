package auth

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

func TestOpenTwoFactorSessionNeedsKeyAndCode(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	database, err := store.Open(ctx, filepath.Join(root, "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	service, err := NewService(database, filepath.Join(root, "admin-setup-token"), slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError})), box)
	if err != nil {
		t.Fatal(err)
	}
	setupAdmin(t, service, filepath.Join(root, "admin-setup-token"))
	baseTime := time.Unix(1700000000, 0).UTC()
	service.now = func() time.Time { return baseTime }
	key, err := service.CreateAPIKey(ctx, "desktop")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := service.OpenTwoFactorSession(ctx, key.Key, "127.0.0.1", "123456"); !errors.Is(err, ErrTwoFactorNotConfigured) {
		t.Fatalf("before 2FA setup = %v, want ErrTwoFactorNotConfigured", err)
	}
	setup, err := service.BeginTwoFactorSetup(ctx)
	if err != nil {
		t.Fatal(err)
	}
	code, err := TOTPCode(setup.Secret, baseTime)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.OpenTwoFactorSession(ctx, key.Key, "127.0.0.1", code); !errors.Is(err, ErrTwoFactorNotEnabled) {
		t.Fatalf("2FA configured but off = %v, want ErrTwoFactorNotEnabled", err)
	}
	if err := service.EnableTwoFactor(ctx, code); err != nil {
		t.Fatal(err)
	}
	if _, err := service.OpenTwoFactorSession(ctx, "hxk_unknown", "127.0.0.1", code); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("unknown key = %v, want ErrSessionExpired", err)
	}
	if _, err := service.OpenTwoFactorSession(ctx, key.Key, "127.0.0.1", "000000"); !errors.Is(err, ErrInvalidTwoFactorCode) {
		t.Fatalf("wrong code = %v, want ErrInvalidTwoFactorCode", err)
	}

	session, err := service.OpenTwoFactorSession(ctx, key.Key, "127.0.0.1", code)
	if err != nil {
		t.Fatal(err)
	}
	if session.Token == "" || session.CSRFToken == "" || session.Token == key.Key {
		t.Fatalf("session = %+v", session)
	}
	status, err := service.TwoFactorStatus(ctx, session.Token)
	if err != nil || !status.Enabled || !status.Verified {
		t.Fatalf("opened session status = %+v %v, want enabled and verified", status, err)
	}
	if !session.ExpiresAt.Equal(baseTime.Add(twoFactorSessionTTL)) {
		t.Fatalf("expires %v, want %v", session.ExpiresAt, baseTime.Add(twoFactorSessionTTL))
	}

	// The two-factor window lapses like any verified session's.
	service.now = func() time.Time { return baseTime.Add(twoFactorVerificationTTL + time.Second) }
	if lapsed, err := service.TwoFactorStatus(ctx, session.Token); err != nil || lapsed.Verified {
		t.Fatalf("after the TTL = %+v %v, want unverified", lapsed, err)
	}

	// Revoking the key does not end a session it already opened, but stops new ones.
	if err := service.RevokeAPIKey(ctx, key.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.OpenTwoFactorSession(ctx, key.Key, "127.0.0.1", code); !errors.Is(err, ErrSessionExpired) {
		t.Fatalf("revoked key = %v, want ErrSessionExpired", err)
	}
}
