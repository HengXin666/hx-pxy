package clientprofile

import (
	"context"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/sysproxy"
)

// fakeSystemProxy records the desktop proxy the service writes.
type fakeSystemProxy struct {
	enabled  bool
	port     int
	pending  bool
	disables int
}

func (p *fakeSystemProxy) Enable(_ context.Context, _ string, port int) error {
	p.enabled, p.port, p.pending = true, port, true
	return nil
}

func (p *fakeSystemProxy) Disable(context.Context) error {
	p.disables++
	p.enabled, p.port, p.pending = false, 0, false
	return nil
}

func (p *fakeSystemProxy) Pending() bool    { return p.pending }
func (p *fakeSystemProxy) Desktop() string  { return "test" }
func (p *fakeSystemProxy) Bypass() []string { return nil }
func (p *fakeSystemProxy) ReadAll(context.Context) []sysproxy.BackendValue {
	return nil
}
func (p *fakeSystemProxy) Applied(context.Context, string, int) (bool, error) {
	return p.enabled, nil
}

// R7: with no data plane serving, the desktop proxy is restored instead of
// pointing at a dead mixed port; once one serves again it follows the stored
// switch, which itself never changes.
func TestFollowDataPlaneRestoresTheDesktopProxyWhileNothingServes(t *testing.T) {
	proxy := &fakeSystemProxy{}
	service, _, _ := newTestService(t, WithSystemProxy(proxy))
	ctx := context.Background()
	if err := service.SetSystemProxy(ctx, true, nil); err != nil {
		t.Fatal(err)
	}
	if !proxy.enabled {
		t.Fatal("system proxy switch on did not write the desktop proxy")
	}

	if err := service.FollowDataPlane(ctx, false); err != nil {
		t.Fatal(err)
	}
	if proxy.enabled || proxy.pending {
		t.Fatalf("desktop proxy with no data plane = %+v, want restored", proxy)
	}
	settings, err := service.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !settings.SystemProxy {
		t.Fatal("stored system proxy switch was turned off")
	}

	if err := service.FollowDataPlane(ctx, true); err != nil {
		t.Fatal(err)
	}
	if !proxy.enabled || proxy.port != settings.Ports.Mixed {
		t.Fatalf("desktop proxy once serving = %+v, want the mixed port %d", proxy, settings.Ports.Mixed)
	}
}

// With the switch off, a data plane coming back leaves the desktop alone.
func TestFollowDataPlaneLeavesTheDesktopAloneWithTheSwitchOff(t *testing.T) {
	proxy := &fakeSystemProxy{}
	service, _, _ := newTestService(t, WithSystemProxy(proxy))
	ctx := context.Background()
	for _, serving := range []bool{false, true} {
		if err := service.FollowDataPlane(ctx, serving); err != nil {
			t.Fatal(err)
		}
		if proxy.enabled {
			t.Fatalf("serving=%v with the switch off wrote the desktop proxy", serving)
		}
	}
}
