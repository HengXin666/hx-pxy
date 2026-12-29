package clientprofile

import (
	"context"
	"testing"
)

// The check only reads: it never applies a document or writes a setting,
// also while another client owns the TUN.
func TestLeakCheckChangesNothing(t *testing.T) {
	saved := leakTargets
	t.Cleanup(func() { leakTargets = saved })
	leakTargets.proxy, leakTargets.self, leakTargets.ipv6 = "http://127.0.0.1:1/", "http://127.0.0.1:1/", "http://[::1]:1/"
	leakTargets.stun, leakTargets.routeV4, leakTargets.routeV6 = "127.0.0.1:1", "127.0.0.1:53", "[::1]:53"
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	dataplane.tun = TUNAvailability{Available: false, Reason: TUNReasonForeignTUN, Foreign: []string{"Meta"}}
	before, err := service.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	applies, revision := dataplane.applies, service.Revision()
	result, err := service.LeakCheck(ctx)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := service.Settings(ctx)
	if dataplane.applies != applies || service.Revision() != revision || after.Ports != before.Ports {
		t.Fatalf("leak check changed state: applies %d→%d, revision %d→%d, ports %+v→%+v",
			applies, dataplane.applies, revision, service.Revision(), before.Ports, after.Ports)
	}
	if result.TUNOwner != LeakOwnerForeign || len(result.ForeignTUN) != 1 || !result.Exits.Proxy.Skipped {
		t.Fatalf("result = %+v, want the foreign TUN reported and the proxy probe skipped", result)
	}
	if len(result.Path) != 6 {
		t.Fatalf("path = %+v, want six hops", result.Path)
	}
}

func TestSetStrictModeStoresAndRejects(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()
	if err := service.SetStrictMode(ctx, StrictMode{Enabled: true}, nil); err != nil {
		t.Fatal(err)
	}
	settings, _ := service.Settings(ctx)
	if settings.StrictMode != (StrictMode{Enabled: true, IPv6: IPv6Block}) {
		t.Fatalf("strict mode = %+v", settings.StrictMode)
	}
	if err := service.SetStrictMode(ctx, StrictMode{IPv6: "nope"}, nil); err == nil {
		t.Fatal("invalid ipv6 policy accepted")
	}
}
