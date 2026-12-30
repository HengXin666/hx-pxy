package clientprofile

import (
	"context"
	"errors"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/sysproxy"
)

// factsSystemProxy answers Applied from fixed values.
type factsSystemProxy struct {
	applied    bool
	err        error
	host       string
	port, read int
}

func (f *factsSystemProxy) Enable(context.Context, string, int) error { return nil }
func (f *factsSystemProxy) Disable(context.Context) error             { return nil }
func (f *factsSystemProxy) Pending() bool                             { return false }
func (f *factsSystemProxy) Desktop() string                           { return "kde" }
func (f *factsSystemProxy) Bypass() []string                          { return nil }
func (f *factsSystemProxy) ReadAll(context.Context) []sysproxy.BackendValue {
	return []sysproxy.BackendValue{{Name: "gsettings", Mode: "manual", Host: "127.0.0.1", Port: 12334}}
}
func (f *factsSystemProxy) Applied(_ context.Context, host string, port int) (bool, error) {
	f.read++
	f.host, f.port = host, port
	return f.applied, f.err
}

func saveSwitches(t *testing.T, service *Service, tun, systemProxy bool) Settings {
	t.Helper()
	settings, err := service.Settings(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings.TUN, settings.SystemProxy = tun, systemProxy
	if err := service.saveSettings(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestStatusTUNActiveReportsFact(t *testing.T) {
	cases := []struct {
		name    string
		enabled bool
		stopped bool
		fact    DataplaneTUN
		tun     TUNAvailability
		active  bool
		reason  string
		cause   string
	}{
		{name: "active", enabled: true, fact: DataplaneTUN{InDocument: true, DeviceUp: true}, active: true},
		{name: "switched off", fact: DataplaneTUN{InDocument: true, DeviceUp: true}},
		{name: "device down", enabled: true, fact: DataplaneTUN{InDocument: true}, reason: TUNActiveDeviceDown},
		{name: "not running", enabled: true, stopped: true, fact: DataplaneTUN{InDocument: true, DeviceUp: true}, reason: TUNActiveDataplaneNotRunning},
		{name: "withheld", enabled: true, fact: DataplaneTUN{Withheld: true},
			tun:    TUNAvailability{Reason: TUNReasonForeignTUN, Foreign: []string{"tun0"}},
			reason: TUNActiveWithheld, cause: TUNReasonForeignTUN},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service, dataplane, _ := newTestService(t)
			saveSwitches(t, service, tc.enabled, false)
			dataplane.tunFact, dataplane.stopped = tc.fact, tc.stopped
			if tc.tun.Reason != "" {
				dataplane.tun = tc.tun
			}
			status, err := service.Status(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if status.TUN.Enabled != tc.enabled || status.TUN.Active != tc.active || status.TUN.ActiveReason != tc.reason {
				t.Fatalf("tun = %+v, want enabled=%v active=%v reason=%q", status.TUN, tc.enabled, tc.active, tc.reason)
			}
			if status.TUN.Reason != tc.cause {
				t.Fatalf("tun.reason = %q, want %q", status.TUN.Reason, tc.cause)
			}
		})
	}
}

func TestStatusSystemProxyApplied(t *testing.T) {
	proxy := &factsSystemProxy{applied: true}
	service, _, _ := newTestService(t, WithSystemProxy(proxy))
	settings := saveSwitches(t, service, false, true)

	status, err := service.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !status.SystemProxy.Enabled || !status.SystemProxy.Applied {
		t.Fatalf("systemProxy = %+v, want enabled and applied", status.SystemProxy)
	}
	if proxy.host != "127.0.0.1" || proxy.port != settings.Ports.Mixed {
		t.Fatalf("read back %s:%d, want 127.0.0.1:%d", proxy.host, proxy.port, settings.Ports.Mixed)
	}
	if backends := status.SystemProxy.Backends; len(backends) != 1 || backends[0].Name != "gsettings" || backends[0].Port != 12334 {
		t.Fatalf("systemProxy.backends = %+v", backends)
	}

	proxy.applied, proxy.err = true, errors.New("kreadconfig6: exit status 1")
	if status, _ = service.Status(context.Background()); status.SystemProxy.Applied {
		t.Fatal("failed read-back reported applied")
	}

	proxy.err = nil
	saveSwitches(t, service, false, false)
	reads := proxy.read
	if status, _ = service.Status(context.Background()); status.SystemProxy.Applied || proxy.read != reads {
		t.Fatalf("switched off: applied=%v, read-backs %d -> %d", status.SystemProxy.Applied, reads, proxy.read)
	}
}
