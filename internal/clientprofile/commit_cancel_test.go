package clientprofile

import (
	"context"
	"errors"
	"testing"
)

// The 2026-12-28 00:49 incident: PUT /mode global outlived the GUI's 15 s
// timeout, the request context was cancelled mid-apply, the apply failed and
// the revert ran on the same cancelled context, so the store kept
// mode: global and every later apply published it.
func TestCancelledRequestDuringFailedApplyRestoresSettings(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	profile := createLocal(t, service, "a", "rules: [MATCH,DIRECT]\n")
	if err := service.ActivateProfile(context.Background(), profile.ID, nil); err != nil {
		t.Fatal(err)
	}
	request, cancel := context.WithCancel(context.Background())
	defer cancel()
	failures := 1
	dataplane.applyHook = func(ctx context.Context) error {
		if failures == 0 {
			return nil
		}
		failures--
		cancel()
		return errors.New("reload Mihomo: " + context.Canceled.Error())
	}
	err := service.SetMode(request, ModeGlobal, nil)
	var compileErr *CompileError
	if !errors.As(err, &compileErr) {
		t.Fatalf("err = %v, want compile_failed", err)
	}
	settings, err := service.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if settings.Mode != ModeRule {
		t.Fatalf("mode = %s after a failed switch; it must stay rule", settings.Mode)
	}
	last := dataplane.applied[len(dataplane.applied)-1]
	if last.Mode != ModeRule {
		t.Fatalf("re-applied document has mode %q, want rule", last.Mode)
	}
}

// A data plane that only fails because the caller went away must still be
// given a live context: the apply is a transaction the caller cannot abort.
func TestApplyContextOutlivesTheRequest(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	request, cancel := context.WithCancel(context.Background())
	defer cancel()
	dataplane.applyHook = func(ctx context.Context) error {
		cancel()
		return ctx.Err()
	}
	if err := service.SetMode(request, ModeDirect, nil); err != nil {
		t.Fatalf("SetMode = %v; a cancelled caller must not fail the apply", err)
	}
	if settings, _ := service.Settings(context.Background()); settings.Mode != ModeDirect {
		t.Fatalf("mode = %s, want direct", settings.Mode)
	}
}
