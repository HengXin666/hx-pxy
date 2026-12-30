package sysproxy

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fakeDesktop is kioslaverc and gsettings in memory.
type fakeDesktop struct {
	mu        sync.Mutex
	kde       map[string]string
	gnome     map[string]string
	signals   int
	available map[string]bool
	calls     []string
	signalErr error
}

func newFakeDesktop() *fakeDesktop {
	return &fakeDesktop{
		kde:       map[string]string{"ProxyType": "0", "NoProxyFor": "corp.example"},
		gnome:     map[string]string{"org.gnome.system.proxy mode": "'none'", "org.gnome.system.proxy.http port": "0"},
		available: map[string]bool{"kwriteconfig6": true, "gsettings": true},
	}
}

func (f *fakeDesktop) Available(name string) bool { return f.available[name] }

func (f *fakeDesktop) Run(_ context.Context, name string, args ...string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	switch name {
	case "kreadconfig6":
		return f.kde[args[len(args)-1]], nil
	case "kwriteconfig6":
		key := args[5]
		if args[6] == "--delete" {
			delete(f.kde, key)
		} else {
			f.kde[key] = args[6]
		}
	case "dbus-send":
		f.signals++
		if f.signalErr != nil {
			return "", f.signalErr
		}
	case "gsettings":
		if args[0] == "writable" {
			return "true", nil
		}
		key := args[1] + " " + args[2]
		if args[0] == "get" {
			value, ok := f.gnome[key]
			if !ok {
				value = "''"
			}
			return value, nil
		}
		f.gnome[key] = args[3]
	}
	return "", nil
}

func newTestService(t *testing.T, desktop string, runner Runner) (*Service, Config) {
	t.Helper()
	root := t.TempDir()
	config := Config{
		StateDirectory:  filepath.Join(root, "state", "hx-pxy"),
		EnvironmentFile: filepath.Join(root, "config", "environment.d", "90-hx-pxy.conf"),
		CurrentDesktop:  desktop,
		Runner:          runner,
	}
	service, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	return service, config
}

func TestKDEEnableDisableRestoresOriginals(t *testing.T) {
	fake := newFakeDesktop()
	service, config := newTestService(t, "KDE", fake)
	if service.Desktop() != DesktopKDE {
		t.Fatalf("desktop = %s", service.Desktop())
	}
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 7897); err != nil {
		t.Fatal(err)
	}
	if fake.kde["ProxyType"] != "1" || fake.kde["httpProxy"] != "http://127.0.0.1 7897" || fake.signals != 1 {
		t.Fatalf("kde after enable = %v signals=%d", fake.kde, fake.signals)
	}
	if !service.Pending() {
		t.Fatal("no restore record after enable")
	}
	env, err := os.ReadFile(config.EnvironmentFile)
	if err != nil || !strings.Contains(string(env), "http_proxy=http://127.0.0.1:7897") {
		t.Fatalf("environment file = %q, %v", env, err)
	}
	// A second enable (port change, restart) must keep the pre-hx values.
	if err := service.Enable(ctx, "127.0.0.1", 7898); err != nil {
		t.Fatal(err)
	}
	if err := service.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.kde["ProxyType"] != "0" || fake.kde["NoProxyFor"] != "corp.example" {
		t.Fatalf("kde after disable = %v, want originals", fake.kde)
	}
	if _, exists := fake.kde["httpProxy"]; exists {
		t.Fatal("a key that was never set is not deleted again")
	}
	if service.Pending() {
		t.Fatal("restore record left behind")
	}
	if _, err := os.Stat(config.EnvironmentFile); !os.IsNotExist(err) {
		t.Fatal("environment file not removed")
	}
}

func TestGNOMEEnableDisable(t *testing.T) {
	fake := newFakeDesktop()
	service, _ := newTestService(t, "ubuntu:GNOME", fake)
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 7897); err != nil {
		t.Fatal(err)
	}
	if fake.gnome["org.gnome.system.proxy mode"] != "'manual'" || fake.gnome["org.gnome.system.proxy.http port"] != "7897" {
		t.Fatalf("gnome = %v", fake.gnome)
	}
	if last := fake.calls[len(fake.calls)-1]; !strings.Contains(last, "org.gnome.system.proxy mode") {
		t.Fatalf("mode is not written last: %s", last)
	}
	if err := service.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.gnome["org.gnome.system.proxy mode"] != "'none'" || fake.gnome["org.gnome.system.proxy.http port"] != "0" {
		t.Fatalf("gnome after disable = %v", fake.gnome)
	}
}

// TestEnvOnlyKeepsAnExistingFile: a machine with neither kwriteconfig6 nor
// gsettings has only the environment file.
func TestEnvOnlyKeepsAnExistingFile(t *testing.T) {
	fake := newFakeDesktop()
	fake.available = map[string]bool{}
	service, config := newTestService(t, "Hyprland", fake)
	if service.Desktop() != DesktopEnv {
		t.Fatalf("desktop = %s", service.Desktop())
	}
	if err := os.MkdirAll(filepath.Dir(config.EnvironmentFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.EnvironmentFile, []byte("EDITOR=vim\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 7897); err != nil {
		t.Fatal(err)
	}
	if len(fake.calls) != 0 {
		t.Fatalf("env desktop ran commands: %v", fake.calls)
	}
	if err := service.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if contents, _ := os.ReadFile(config.EnvironmentFile); string(contents) != "EDITOR=vim\n" {
		t.Fatalf("environment file = %q, want the original back", contents)
	}
}

// TestRestoreAfterCrash: a record written by an earlier process is restored
// by a new one, the path the daemon takes at startup.
func TestRestoreAfterCrash(t *testing.T) {
	fake := newFakeDesktop()
	service, config := newTestService(t, "KDE", fake)
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 7897); err != nil {
		t.Fatal(err)
	}
	restarted, err := New(config)
	if err != nil {
		t.Fatal(err)
	}
	if !restarted.Pending() {
		t.Fatal("restarted service does not see the record")
	}
	if err := restarted.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.kde["ProxyType"] != "0" {
		t.Fatalf("kde = %v", fake.kde)
	}
	if err := restarted.Disable(ctx); err != nil {
		t.Fatalf("second disable without a record: %v", err)
	}
}

func TestKDEWithoutToolFallsBackToEnv(t *testing.T) {
	fake := newFakeDesktop()
	fake.available = map[string]bool{}
	service, _ := newTestService(t, "KDE", fake)
	if service.Desktop() != DesktopEnv {
		t.Fatalf("desktop = %s", service.Desktop())
	}
}

// TestEnableDisableDropsForeignLocalProxy: coming from Verge, KDE points at
// 127.0.0.1 7897. Turning hx-pxy's proxy off must leave no proxy, not
// Verge's dead port, and say so in the log.
func TestEnableDisableDropsForeignLocalProxy(t *testing.T) {
	fake := newFakeDesktop()
	fake.kde = map[string]string{
		"ProxyType": "1", "httpProxy": "http://127.0.0.1 7897", "httpsProxy": "http://127.0.0.1 7897",
		"socksProxy": "socks://127.0.0.1 7897", "NoProxyFor": "corp.example",
	}
	var logs bytes.Buffer
	root := t.TempDir()
	service, err := New(Config{
		StateDirectory:  filepath.Join(root, "state"),
		EnvironmentFile: filepath.Join(root, "env", "90-hx-pxy.conf"),
		CurrentDesktop:  "KDE",
		Runner:          fake,
		Logger:          slog.New(slog.NewTextHandler(&logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 7890); err != nil {
		t.Fatal(err)
	}
	if err := service.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.kde["ProxyType"] != "0" {
		t.Fatalf("ProxyType = %q, want 0", fake.kde["ProxyType"])
	}
	for _, key := range []string{"httpProxy", "httpsProxy", "socksProxy"} {
		if value, exists := fake.kde[key]; exists {
			t.Fatalf("%s restored to %q", key, value)
		}
	}
	if fake.kde["NoProxyFor"] != "corp.example" {
		t.Fatalf("NoProxyFor = %q, want the original", fake.kde["NoProxyFor"])
	}
	if !strings.Contains(logs.String(), "127.0.0.1:7897") {
		t.Fatalf("no log line about the dropped proxy: %q", logs.String())
	}
}

// TestRemoteProxyIsRestored: a proxy on another host is the user's own
// setting and comes back verbatim.
func TestRemoteProxyIsRestored(t *testing.T) {
	fake := newFakeDesktop()
	fake.gnome["org.gnome.system.proxy mode"] = "'manual'"
	fake.gnome["org.gnome.system.proxy.http host"] = "'proxy.corp.example'"
	fake.gnome["org.gnome.system.proxy.http port"] = "3128"
	service, _ := newTestService(t, "GNOME", fake)
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 7890); err != nil {
		t.Fatal(err)
	}
	if err := service.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.gnome["org.gnome.system.proxy mode"] != "'manual'" || fake.gnome["org.gnome.system.proxy.http host"] != "'proxy.corp.example'" {
		t.Fatalf("gnome after disable = %v", fake.gnome)
	}
}

func TestGNOMELocalProxyBecomesNone(t *testing.T) {
	fake := newFakeDesktop()
	fake.gnome["org.gnome.system.proxy mode"] = "'manual'"
	fake.gnome["org.gnome.system.proxy.http host"] = "'127.0.0.1'"
	fake.gnome["org.gnome.system.proxy.http port"] = "7897"
	service, _ := newTestService(t, "GNOME", fake)
	ctx := context.Background()
	if err := service.Enable(ctx, "127.0.0.1", 7890); err != nil {
		t.Fatal(err)
	}
	if err := service.Disable(ctx); err != nil {
		t.Fatal(err)
	}
	if fake.gnome["org.gnome.system.proxy mode"] != "'none'" || fake.gnome["org.gnome.system.proxy.http port"] != "0" {
		t.Fatalf("gnome after disable = %v", fake.gnome)
	}
}
