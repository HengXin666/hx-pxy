package clientprofile

import (
	"context"
	"encoding/json"
	"testing"
)

// Clash Verge holds 12333: the data plane moved the mixed port to 12334.
// /status reports the port that serves (12334), keeps the stored one under
// ports.configured, and the system proxy and its read-back follow the served
// port instead of pointing the desktop at Clash's listener.
func TestStatusReportsTheServedClientPorts(t *testing.T) {
	proxy := &fakeSystemProxy{}
	service, dataplane, _ := newTestService(t, WithSystemProxy(proxy))
	ctx := context.Background()
	settings, err := service.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stored := settings.Ports.Mixed
	dataplane.mu.Lock()
	dataplane.ports = DataplanePorts{Known: true, Mixed: stored + 1, Socks: 2335}
	dataplane.coexist = "foreign_tun"
	dataplane.mu.Unlock()

	status, err := service.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Ports.Mixed != stored+1 || status.Ports.Socks != 2335 {
		t.Fatalf("ports = %+v, want the served mixed %d and socks 2335", status.Ports, stored+1)
	}
	if status.Ports.Configured.Mixed != stored || status.Ports.Configured.Socks != settings.Ports.Socks {
		t.Fatalf("configured = %+v, want the stored ports", status.Ports.Configured)
	}
	if status.Dataplane.Coexist != "foreign_tun" {
		t.Fatalf("dataplane.coexist = %q, want foreign_tun", status.Dataplane.Coexist)
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Ports struct {
			Mixed      int `json:"mixed"`
			Configured struct {
				Mixed int `json:"mixed"`
			} `json:"configured"`
		} `json:"ports"`
		Dataplane struct {
			Coexist string `json:"coexist"`
		} `json:"dataplane"`
	}
	if err := json.Unmarshal(encoded, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Ports.Mixed != stored+1 || wire.Ports.Configured.Mixed != stored || wire.Dataplane.Coexist != "foreign_tun" {
		t.Fatalf("wire = %+v, want mixed %d, configured.mixed %d, dataplane.coexist foreign_tun", wire, stored+1, stored)
	}

	if err := service.SetSystemProxy(ctx, true, nil); err != nil {
		t.Fatal(err)
	}
	if proxy.port != stored+1 {
		t.Fatalf("system proxy port = %d, want the served %d", proxy.port, stored+1)
	}
}

// While nothing runs the stored ports are all there is.
func TestStatusReportsTheStoredPortsWhileNothingRuns(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	dataplane.mu.Lock()
	dataplane.stopped = true
	dataplane.mu.Unlock()
	settings, err := service.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	status, err := service.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if status.Ports.Mixed != settings.Ports.Mixed || status.Ports.Configured.Mixed != settings.Ports.Mixed {
		t.Fatalf("ports = %+v, want the stored mixed %d", status.Ports, settings.Ports.Mixed)
	}
}
