package clientprofile

import (
	"context"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/procunit"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
)

type fakeOwners struct {
	owners map[string]procunit.Owner // source -> owner
	asked  int
}

func (f *fakeOwners) Owners(sockets []procunit.Socket) map[procunit.Socket]procunit.Owner {
	f.asked += len(sockets)
	out := map[procunit.Socket]procunit.Owner{}
	for _, socket := range sockets {
		if owner, ok := f.owners[socket.Source.String()]; ok {
			out[socket] = owner
		}
	}
	return out
}

// The 节点看板 names a webx service, not python3: the owner is looked up once when the connection appears,
// a miss is retried while the connection is young, and two services of one interpreter stay two consumers.
func TestUsageNamesTheWebxServiceBehindAConnection(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	owners := &fakeOwners{owners: map[string]procunit.Owner{
		"198.18.0.1:40001": {PID: 41, Process: "python3", Service: "hark2api", Unit: "hxwebx-hark2api.scope", Raw: "hxwebx-hark2api-1767.scope"},
	}}
	service, dataplane, _ := newTestService(t, WithClock(func() time.Time { return now }), WithApps(nil), WithOwners(owners))
	a := Connection{ID: "a", Network: "tcp", ProcessPath: "/usr/bin/python3", Source: "198.18.0.1:40001", Start: now, Chains: []string{"HK 01", "节点选择"}}
	b := Connection{ID: "b", Network: "tcp", ProcessPath: "/usr/bin/python3", Source: "198.18.0.1:40002", Start: now, Chains: []string{"HK 01", "节点选择"}}
	dataplane.connections = []Connection{a, b}
	ctx := context.Background()
	if _, err := service.Usage(ctx, usage.Window15m); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	owners.owners["198.18.0.1:40002"] = procunit.Owner{PID: 42, Process: "python3", Service: "pq-runner", Unit: "hx-app-svc-pq-runner.service", Raw: "hx-app-svc-pq-runner.service"}
	view, err := service.Usage(ctx, usage.Window15m)
	if err != nil {
		t.Fatal(err)
	}
	labels := map[string]bool{}
	for _, consumer := range view.Consumers {
		if consumer.Connections > 0 {
			labels[consumer.Label] = true
		}
	}
	if !labels["hark2api"] || !labels["pq-runner"] || len(labels) != 2 {
		t.Fatalf("consumers = %+v", view.Consumers)
	}
	if owners.asked != 3 {
		t.Fatalf("asked %d sockets, want a once, b twice (retried while young)", owners.asked)
	}
	now = now.Add(20 * time.Second)
	if _, err := service.Usage(ctx, usage.Window15m); err != nil {
		t.Fatal(err)
	}
	if owners.asked != 3 {
		t.Fatalf("a known owner was asked again: %d", owners.asked)
	}
}
