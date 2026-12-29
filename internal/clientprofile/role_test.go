package clientprofile

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// vergeHost is a machine where Clash Verge runs in service mode: its GUI and
// a sidecar core as the user, the root service and its core, an autostart
// entry, and the service socket.
type vergeHost struct {
	proc      *takeoverProc
	stops     *int
	autostart string
	entry     string
	detector  *VergeDetector
}

const vergeEntry = "[Desktop Entry]\nExec=clash-verge\n"

func newVergeHost(t *testing.T) *vergeHost {
	t.Helper()
	proc := newTakeoverProc(t)
	proc.add(5089, "clash-verge", 1000, "S")
	proc.add(5090, "verge-mihomo", 1000, "S")
	proc.add(1638, "clash-verge-ser", 0, "S")
	proc.add(7025, "verge-mihomo", 0, "S")
	socket, stops := fakeVergeService(t, http.StatusOK)
	autostart := t.TempDir()
	entry := writeAutostart(t, autostart, "Clash Verge.desktop", vergeEntry)
	verge := t.TempDir()
	if err := os.WriteFile(filepath.Join(verge, "verge.yaml"), []byte("verge_mixed_port: 12333\nverge_socks_port: 17897\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	detector := &VergeDetector{Run: (&fakeSystemctl{enabled: "enabled", active: "active"}).run, ProcRoot: proc.root,
		Takeover: newTestTakeover(proc, socket, autostart), Directory: verge}
	return &vergeHost{proc: proc, stops: stops, autostart: autostart, entry: entry, detector: detector}
}

// untouched fails the test when anything of Verge was acted on.
func (h *vergeHost) untouched(t *testing.T) {
	t.Helper()
	if len(h.proc.signals) != 0 || *h.stops != 0 {
		t.Fatalf("Verge touched: signals = %v service stops = %d", h.proc.signals, *h.stops)
	}
	if content, err := os.ReadFile(h.entry); err != nil || string(content) != vergeEntry {
		t.Fatalf("autostart entry changed: %q %v", content, err)
	}
}

func newRoleService(t *testing.T, host *vergeHost, proxy *fakeSystemProxy) (*Service, *fakeDataplane) {
	t.Helper()
	options := []Option{WithSystemProxy(proxy)}
	if host != nil {
		options = append(options, WithVergeDetector(host.detector))
	}
	service, dataplane, _ := newTestService(t, options...)
	service.portFree = func(int) bool { return true }
	return service, dataplane
}

func TestStartupWithVergeChoosesServiceRoleAndTouchesNothing(t *testing.T) {
	ctx := context.Background()
	host := newVergeHost(t)
	proxy := &fakeSystemProxy{}
	service, _ := newRoleService(t, host, proxy)
	// An install from before roles: TUN and the system proxy were on, the
	// mixed port is Verge's default.
	if err := service.saveSettings(ctx, Settings{Mode: ModeRule, TUN: true, SystemProxy: true, Ports: Ports{Mixed: 7897, HTTP: 12333}}); err != nil {
		t.Fatal(err)
	}
	if err := service.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	host.untouched(t)
	if proxy.enabled {
		t.Fatal("service role wrote the desktop system proxy")
	}
	settings, err := service.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Role != RoleService || settings.RoleReason != RoleReasonVerge || !service.ServiceRole() {
		t.Fatalf("role = %q %q", settings.Role, settings.RoleReason)
	}
	// 7897 is a Clash port, 12333 and 17897 are in verge.yaml.
	if want := (Ports{Mixed: 17898, HTTP: 17899}); settings.Ports != want {
		t.Fatalf("ports = %+v, want %+v", settings.Ports, want)
	}
	if !settings.TUN || !settings.SystemProxy {
		t.Fatal("stored switches changed; they come back with the desktop role")
	}
	document, err := service.ClientDocument(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if document.TUN || !document.Service {
		t.Fatalf("document TUN = %v Service = %v", document.TUN, document.Service)
	}
	status, err := service.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Role.Current != RoleService || status.TUN.Enabled || status.SystemProxy.Enabled || status.TUN.Reason != TUNReasonServiceRole {
		t.Fatalf("status role = %+v tun = %+v systemProxy = %+v", status.Role, status.TUN, status.SystemProxy)
	}
	wantPlan := []string{TakeoverVergeGUI, TakeoverVergeCore, TakeoverVergeAutostart, TakeoverTUN, TakeoverSystemProxy}
	if !reflect.DeepEqual(status.Role.Takeover, wantPlan) {
		t.Fatalf("takeover plan = %v", status.Role.Takeover)
	}
	// A data plane that comes back (FollowDataPlane) touches nothing either.
	if err := service.FollowDataPlane(ctx, true); err != nil {
		t.Fatal(err)
	}
	host.untouched(t)
	if proxy.enabled {
		t.Fatalf("follow wrote the system proxy: %+v", proxy)
	}
}

func TestServiceRoleRefusesDesktopSwitchesAndRestoresProxy(t *testing.T) {
	ctx := context.Background()
	proxy := &fakeSystemProxy{pending: true} // a restore record of the desktop role before
	service, _ := newRoleService(t, nil, proxy)
	if err := service.saveSettings(ctx, Settings{Mode: ModeRule, SystemProxy: true, Role: RoleService, RoleReason: RoleReasonUser}); err != nil {
		t.Fatal(err)
	}
	if err := service.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if proxy.enabled || proxy.disables != 1 {
		t.Fatalf("system proxy = %+v, want restored once", proxy)
	}
	for name, set := range map[string]func() error{
		"tun":          func() error { return service.SetTUN(ctx, true, nil) },
		"system proxy": func() error { return service.SetSystemProxy(ctx, true, nil) },
	} {
		if err := set(); !errors.Is(err, ErrServiceRole) {
			t.Fatalf("%s on in service role = %v, want ErrServiceRole", name, err)
		}
	}
	// Off is still accepted: it touches nothing.
	if err := service.SetTUN(ctx, false, nil); err != nil {
		t.Fatal(err)
	}
}

func TestSetRoleDesktopNeedsConfirmThenTakesOverAndPersists(t *testing.T) {
	ctx := context.Background()
	host := newVergeHost(t)
	proxy := &fakeSystemProxy{}
	service, _ := newRoleService(t, host, proxy)
	if err := service.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if err := service.SetRole(ctx, RoleDesktop, false, nil); !errors.Is(err, ErrConfirmRequired) {
		t.Fatalf("unconfirmed switch = %v", err)
	}
	host.untouched(t)
	if settings, _ := service.Settings(ctx); settings.Role != RoleService {
		t.Fatalf("unconfirmed switch persisted role %q", settings.Role)
	}
	if err := service.SetRole(ctx, "proxy", true, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("bad role = %v", err)
	}

	if err := service.SetRole(ctx, RoleDesktop, true, nil); err != nil {
		t.Fatal(err)
	}
	if len(host.proc.signals) == 0 || *host.stops != 1 {
		t.Fatalf("confirmed switch did not take over: signals = %v stops = %d", host.proc.signals, *host.stops)
	}
	if proxy.enabled {
		t.Fatal("system proxy switch was off; the desktop role must not write it")
	}
	settings, err := service.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.Role != RoleDesktop || settings.RoleReason != RoleReasonUser || service.ServiceRole() {
		t.Fatalf("role = %q %q", settings.Role, settings.RoleReason)
	}
	// A new daemon on the same store keeps the user's role.
	again, _, _ := newTestService(t)
	again.repository = service.repository
	if err := again.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if settings, _ := again.Settings(ctx); settings.Role != RoleDesktop || settings.RoleReason != RoleReasonUser {
		t.Fatalf("role after restart = %q %q", settings.Role, settings.RoleReason)
	}

	// Back to the service: no confirmation, and nothing of Verge is touched.
	signals, stops := len(host.proc.signals), *host.stops
	if err := service.SetRole(ctx, RoleService, false, nil); err != nil {
		t.Fatal(err)
	}
	if len(host.proc.signals) != signals || *host.stops != stops {
		t.Fatal("switching to the service touched Verge")
	}
}

// A desktop role that was only the default (no other proxy at the time)
// does not take over a Verge installed later.
func TestDefaultDesktopRoleDoesNotTakeOverLaterVerge(t *testing.T) {
	ctx := context.Background()
	host := newVergeHost(t)
	service, _ := newRoleService(t, host, &fakeSystemProxy{})
	if err := service.saveSettings(ctx, Settings{Mode: ModeRule, Role: RoleDesktop, RoleReason: RoleReasonAlone}); err != nil {
		t.Fatal(err)
	}
	if err := service.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	host.untouched(t)
}

func TestStartupAloneChoosesDesktopRole(t *testing.T) {
	ctx := context.Background()
	proxy := &fakeSystemProxy{}
	service, _ := newRoleService(t, nil, proxy)
	if err := service.saveSettings(ctx, Settings{Mode: ModeRule, SystemProxy: true, Ports: Ports{Mixed: 7897}}); err != nil {
		t.Fatal(err)
	}
	if err := service.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	settings, _ := service.Settings(ctx)
	if settings.Role != RoleDesktop || settings.RoleReason != RoleReasonAlone || settings.Ports.Mixed != 7897 {
		t.Fatalf("settings = %+v", settings)
	}
	if !proxy.enabled {
		t.Fatal("desktop role did not write the system proxy")
	}
}

func TestStartupWithForeignTUNChoosesServiceRole(t *testing.T) {
	ctx := context.Background()
	service, dataplane := newRoleService(t, nil, &fakeSystemProxy{})
	dataplane.tun = TUNAvailability{Reason: TUNReasonForeignTUN, Foreign: []string{"tailscale-exit"}}
	if err := service.Startup(ctx); err != nil {
		t.Fatal(err)
	}
	if settings, _ := service.Settings(ctx); settings.Role != RoleService || settings.RoleReason != RoleReasonForeignTUN {
		t.Fatalf("role = %q %q", settings.Role, settings.RoleReason)
	}
}
