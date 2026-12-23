package clientprofile

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// #108: a restart (no stop-on-exit marker) leaves the desktop proxy on, so
// the user sees no off/on blip; an exit that stops the data plane (marker
// present) restores it once.
func TestShutdownRestoresTheDesktopProxyOnlyWithTheStopMarker(t *testing.T) {
	for _, withMarker := range []bool{false, true} {
		proxy := &fakeSystemProxy{}
		marker := filepath.Join(t.TempDir(), "dataplane.stop-on-exit")
		service, _, _ := newTestService(t, WithSystemProxy(proxy), WithStopOnExitMarker(marker))
		ctx := context.Background()
		if err := service.SetSystemProxy(ctx, true, nil); err != nil {
			t.Fatal(err)
		}
		if withMarker {
			if err := os.WriteFile(marker, nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if err := service.Shutdown(ctx); err != nil {
			t.Fatal(err)
		}
		want := 0
		if withMarker {
			want = 1
		}
		if proxy.disables != want {
			t.Fatalf("marker=%v: Disable called %d times, want %d", withMarker, proxy.disables, want)
		}
		if withMarker == proxy.enabled {
			t.Fatalf("marker=%v: desktop proxy enabled=%v after shutdown", withMarker, proxy.enabled)
		}
	}
}

// Without a configured marker (tests, other callers) every graceful exit
// restores the desktop proxy as before.
func TestShutdownWithoutMarkerOptionRestores(t *testing.T) {
	proxy := &fakeSystemProxy{}
	service, _, _ := newTestService(t, WithSystemProxy(proxy))
	ctx := context.Background()
	if err := service.SetSystemProxy(ctx, true, nil); err != nil {
		t.Fatal(err)
	}
	if err := service.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if proxy.disables != 1 {
		t.Fatalf("Disable called %d times, want 1", proxy.disables)
	}
}
