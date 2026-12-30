package sysproxy

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// staleGSettings is the owner's KDE machine on 2026-12-30: an older
// hx-pxy left GSettings at its coexist port, which nothing serves.
func staleGSettings(fake *fakeDesktop) {
	fake.gnome["org.gnome.system.proxy mode"] = "'manual'"
	fake.gnome["org.gnome.system.proxy.http host"] = "'127.0.0.1'"
	fake.gnome["org.gnome.system.proxy.http port"] = "12334"
}

func loggedService(t *testing.T, desktop string, runner Runner) (*Service, Config, *bytes.Buffer) {
	t.Helper()
	var logs bytes.Buffer
	root := t.TempDir()
	config := Config{
		StateDirectory:  filepath.Join(root, "state"),
		EnvironmentFile: filepath.Join(root, "env", "90-hx-pxy.conf"),
		CurrentDesktop:  desktop,
		Runner:          runner,
		Logger:          slog.New(slog.NewTextHandler(&logs, nil)),
	}
	service, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	return service, config, &logs
}

func TestKDESessionWritesAndRestoresGSettingsToo(t *testing.T) {
	fake := newFakeDesktop()
	staleGSettings(fake)
	service, _, logs := loggedService(t, "KDE", fake)
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 17897); err != nil {
		t.Fatal(err)
	}
	if fake.kde["httpProxy"] != "http://127.0.0.1 17897" || fake.gnome["org.gnome.system.proxy.http port"] != "17897" {
		t.Fatalf("kde=%v gnome=%v", fake.kde, fake.gnome)
	}
	if applied, err := service.Applied(ctx, "127.0.0.1", 17897); err != nil || !applied {
		t.Fatalf("applied=%v err=%v", applied, err)
	}
	if !strings.Contains(logs.String(), "127.0.0.1:12334") || !strings.Contains(logs.String(), "backend=gsettings") {
		t.Fatalf("no log about the stale GSettings proxy: %q", logs.String())
	}
	if err := service.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.kde["ProxyType"] != "0" || fake.gnome["org.gnome.system.proxy mode"] != "'none'" {
		t.Fatalf("after disable kde=%v gnome=%v", fake.kde, fake.gnome)
	}
}

// TestVersionOneRecordGainsGSettings: a record from 0.3.19 holds only KDE
// while GSettings points at our port; the next Enable snapshots GSettings
// (as unset, it is ours) so Disable turns it off too.
func TestVersionOneRecordGainsGSettings(t *testing.T) {
	fake := newFakeDesktop()
	fake.gnome["org.gnome.system.proxy mode"] = "'manual'"
	fake.gnome["org.gnome.system.proxy.http host"] = "'127.0.0.1'"
	fake.gnome["org.gnome.system.proxy.http port"] = "17897"
	fake.kde = map[string]string{"ProxyType": "1", "httpProxy": "http://127.0.0.1 17897"}
	service, config, _ := loggedService(t, "KDE", fake)
	v1 := `{"version":1,"desktop":"kde","kde":{"ProxyType":"0","NoProxyFor":"corp.example","httpProxy":""},"envExisted":false}`
	if err := os.MkdirAll(config.StateDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.StateDirectory, "restore.json"), []byte(v1), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 17897); err != nil {
		t.Fatal(err)
	}
	record, err := service.readRecord()
	if err != nil || record.Version != 2 || record.Backends[BackendGSettings][gnomeModeKey] != "'none'" {
		t.Fatalf("record = %+v, %v", record, err)
	}
	if err := service.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.kde["ProxyType"] != "0" || fake.kde["NoProxyFor"] != "corp.example" || fake.gnome[gnomeModeKey] != "'none'" {
		t.Fatalf("after disable kde=%v gnome=%v", fake.kde, fake.gnome)
	}
}

// TestDisableSurvivesKIONotifyFailure: at logout the session bus goes
// first and dbus-send fails (#174 note); the files are restored anyway.
func TestDisableSurvivesKIONotifyFailure(t *testing.T) {
	fake := newFakeDesktop()
	service, _, logs := loggedService(t, "KDE", fake)
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 7897); err != nil {
		t.Fatal(err)
	}
	fake.signalErr = errors.New("dbus-send: exit status 1")
	if err := service.Disable(ctx); err != nil {
		t.Fatalf("disable failed on the KIO notification: %v", err)
	}
	if service.Pending() || fake.kde["ProxyType"] != "0" {
		t.Fatalf("pending=%v kde=%v", service.Pending(), fake.kde)
	}
	if !strings.Contains(logs.String(), "KIO not told") {
		t.Fatalf("no warning: %q", logs.String())
	}
}

func TestReadAllReportsEachBackendAndAppliedNeedsAll(t *testing.T) {
	fake := newFakeDesktop()
	service, config, _ := loggedService(t, "KDE", fake)
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 17897); err != nil {
		t.Fatal(err)
	}
	staleGSettings(fake)
	service.readBack = readBack{} // as if the TTL ran out
	values := service.ReadAll(ctx)
	names := []string{}
	for _, value := range values {
		names = append(names, value.Name)
	}
	if !slices.Equal(names, []string{BackendKDE, BackendGSettings, BackendEnv}) {
		t.Fatalf("names = %v", names)
	}
	want := []BackendValue{
		{Name: BackendKDE, Mode: ModeManual, Host: "127.0.0.1", Port: 17897, Source: "kioslaverc [Proxy Settings]"},
		{Name: BackendGSettings, Mode: ModeManual, Host: "127.0.0.1", Port: 12334, Source: "gsettings org.gnome.system.proxy"},
		{Name: BackendEnv, Mode: ModeManual, Host: "127.0.0.1", Port: 17897, Source: config.EnvironmentFile},
	}
	if !slices.Equal(values, want) {
		t.Fatalf("values = %+v", values)
	}
	if applied, err := service.Applied(ctx, "127.0.0.1", 17897); err != nil || applied {
		t.Fatalf("one backend on a dead port reads applied=%v err=%v", applied, err)
	}
}

// memoryGSettings drops every gsettings set, as gsettings does without a
// session bus.
type memoryGSettings struct{ *fakeDesktop }

func (m memoryGSettings) Run(ctx context.Context, name string, args ...string) (string, error) {
	if name == "gsettings" && args[0] == "set" {
		return "", nil
	}
	return m.fakeDesktop.Run(ctx, name, args...)
}

func TestGSettingsWriteThatDidNotLandFails(t *testing.T) {
	fake := newFakeDesktop()
	service, _, _ := loggedService(t, "KDE", memoryGSettings{fake})
	err := service.Enable(context.Background(), "127.0.0.1", 7897)
	if err == nil || !strings.Contains(err.Error(), "no session bus") {
		t.Fatalf("err = %v", err)
	}
	if fake.kde["ProxyType"] != "1" || !service.Pending() {
		t.Fatal("the other backends are still written and the record kept")
	}
}

func TestSessionEnvironment(t *testing.T) {
	exists := func(path string) bool { return path == "/run/user/1000" || path == "/run/user/1000/bus" }
	got := sessionEnvironment([]string{"HOME=/home/hx"}, 1000, exists)
	if !slices.Equal(got, []string{"HOME=/home/hx", "XDG_RUNTIME_DIR=/run/user/1000", "DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus"}) {
		t.Fatalf("got %v", got)
	}
	kept := []string{"DBUS_SESSION_BUS_ADDRESS=unix:path=/tmp/x"}
	if got := sessionEnvironment(kept, 1000, exists); !slices.Equal(got, kept) {
		t.Fatalf("an existing bus address was changed: %v", got)
	}
	if got := sessionEnvironment(nil, 1000, func(string) bool { return false }); len(got) != 0 {
		t.Fatalf("no runtime dir must add nothing: %v", got)
	}
}
