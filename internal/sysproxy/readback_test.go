package sysproxy

import (
	"context"
	"strings"
	"testing"
	"time"
)

func countCalls(fake *fakeDesktop, name string) int {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	count := 0
	for _, call := range fake.calls {
		if strings.HasPrefix(call, name+" ") {
			count++
		}
	}
	return count
}

func TestAppliedKDEReadsBackAndNoticesExternalChange(t *testing.T) {
	fake := newFakeDesktop()
	service, _ := newTestService(t, "KDE", fake)
	clock := time.Unix(1_700_000_000, 0)
	service.config.Now = func() time.Time { return clock }
	ctx := context.Background()

	if applied, err := service.Applied(ctx, "127.0.0.1", 7897); err != nil || applied {
		t.Fatalf("before Enable: applied=%v err=%v", applied, err)
	}
	if err := service.Enable(ctx, "127.0.0.1", 7897); err != nil {
		t.Fatal(err)
	}
	if applied, err := service.Applied(ctx, "127.0.0.1", 7897); err != nil || !applied {
		t.Fatalf("after Enable: applied=%v err=%v", applied, err)
	}
	if applied, _ := service.Applied(ctx, "127.0.0.1", 7898); applied {
		t.Fatal("another port reported applied")
	}
	if applied, _ := service.Applied(ctx, "127.0.0.1", 7897); !applied {
		t.Fatal("our port after asking about another")
	}

	// The user switches the proxy off in System Settings.
	fake.mu.Lock()
	fake.kde["ProxyType"] = "0"
	fake.mu.Unlock()
	reads := countCalls(fake, "kreadconfig6")
	if applied, _ := service.Applied(ctx, "127.0.0.1", 7897); !applied || countCalls(fake, "kreadconfig6") != reads {
		t.Fatal("answer within the cache window should come from the cache")
	}
	clock = clock.Add(readBackTTL)
	if applied, err := service.Applied(ctx, "127.0.0.1", 7897); err != nil || applied {
		t.Fatalf("external change: applied=%v err=%v", applied, err)
	}

	// Pointed at another address by hand, with the colon form.
	fake.mu.Lock()
	fake.kde["ProxyType"] = "1"
	fake.kde["httpProxy"] = "http://127.0.0.1:8080"
	fake.mu.Unlock()
	clock = clock.Add(readBackTTL)
	if applied, _ := service.Applied(ctx, "127.0.0.1", 7897); applied {
		t.Fatal("proxy at another port reported applied")
	}
	fake.mu.Lock()
	fake.kde["httpProxy"] = "http://127.0.0.1:7897"
	fake.mu.Unlock()
	clock = clock.Add(readBackTTL)
	if applied, _ := service.Applied(ctx, "127.0.0.1", 7897); !applied {
		t.Fatal("colon form at our port not recognised")
	}
}

func TestAppliedGNOMEAndEnv(t *testing.T) {
	ctx := context.Background()
	fake := newFakeDesktop()
	gnome, _ := newTestService(t, "GNOME", fake)
	if err := gnome.Enable(ctx, "127.0.0.1", 7897); err != nil {
		t.Fatal(err)
	}
	if applied, err := gnome.Applied(ctx, "127.0.0.1", 7897); err != nil || !applied {
		t.Fatalf("GNOME after Enable: applied=%v err=%v", applied, err)
	}
	if err := gnome.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if applied, _ := gnome.Applied(ctx, "127.0.0.1", 7897); applied {
		t.Fatal("GNOME after Disable reported applied")
	}

	env, _ := newTestService(t, "", &fakeDesktop{available: map[string]bool{}})
	if env.Desktop() != DesktopEnv {
		t.Fatalf("desktop = %s", env.Desktop())
	}
	if applied, err := env.Applied(ctx, "127.0.0.1", 7897); err != nil || applied {
		t.Fatalf("env before Enable: applied=%v err=%v", applied, err)
	}
	if err := env.Enable(ctx, "127.0.0.1", 7897); err != nil {
		t.Fatal(err)
	}
	if applied, err := env.Applied(ctx, "127.0.0.1", 7897); err != nil || !applied {
		t.Fatalf("env after Enable: applied=%v err=%v", applied, err)
	}
}
