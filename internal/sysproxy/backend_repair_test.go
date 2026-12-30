package sysproxy

import (
	"context"
	"maps"
	"testing"
)

func TestBackendRepairPointsClearsAndRestoresGSettingsInAKDESession(t *testing.T) {
	fake := newFakeDesktop()
	staleGSettings(fake)
	service, _ := newTestService(t, "KDE", fake)
	ctx := context.Background()
	before, err := service.ReadBackend(ctx, BackendGSettings)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.PointBackend(ctx, BackendGSettings, "127.0.0.1", 17897); err != nil {
		t.Fatal(err)
	}
	if fake.gnome["org.gnome.system.proxy.http port"] != "17897" || fake.gnome["org.gnome.system.proxy mode"] != "'manual'" {
		t.Fatalf("pointed gnome = %v", fake.gnome)
	}
	if fake.kde["ProxyType"] != "0" {
		t.Fatalf("kde was touched: %v", fake.kde)
	}
	if err := service.ClearBackend(ctx, BackendGSettings); err != nil {
		t.Fatal(err)
	}
	if fake.gnome["org.gnome.system.proxy mode"] != "'none'" {
		t.Fatalf("cleared mode = %q", fake.gnome["org.gnome.system.proxy mode"])
	}
	if err := service.WriteBackend(ctx, BackendGSettings, before); err != nil {
		t.Fatal(err)
	}
	after, _ := service.ReadBackend(ctx, BackendGSettings)
	if !maps.Equal(after, before) {
		t.Fatalf("restored %v, want %v", after, before)
	}
}

func TestBackendRepairRefusesAMissingBackendAndARemoteProxy(t *testing.T) {
	fake := newFakeDesktop()
	fake.available["gsettings"] = false
	fake.kde["ProxyType"], fake.kde["httpProxy"] = "1", "http://proxy.corp 3128"
	service, _ := newTestService(t, "KDE", fake)
	ctx := context.Background()
	if err := service.PointBackend(ctx, BackendGSettings, "127.0.0.1", 17897); err == nil {
		t.Fatal("a backend this machine lacks was written")
	}
	if err := service.ClearBackend(ctx, BackendKDE); err == nil || fake.kde["ProxyType"] != "1" {
		t.Fatalf("a remote proxy was cleared: %v %v", err, fake.kde)
	}
}
