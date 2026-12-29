package clientprofile

import (
	"context"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
)

func TestUsageCountsBytesSinceTheFirstSampleAndJoinsGroupHealth(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	service, dataplane, _ := newTestService(t, WithClock(func() time.Time { return now }), WithApps(nil))
	dataplane.groups = []Group{
		{Name: "节点选择", Type: "Selector", Now: "HK 01", All: []GroupMember{{Name: "HK 01", Delay: 120, Alive: true}, {Name: "JP 02", Alive: false}}},
		{Name: "空组", Type: "URLTest", All: []GroupMember{}},
	}
	connection := Connection{ID: "c1", Process: "firefox", ProcessPath: "/usr/lib/firefox/firefox", Chains: []string{"HK 01", "节点选择"}, Rule: "Match", Upload: 1000, Download: 9000}
	dataplane.connections = []Connection{connection}
	ctx := context.Background()
	if _, err := service.Usage(ctx, usage.Window15m); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Second)
	connection.Upload, connection.Download = 1500, 11000
	opened := Connection{ID: "c2", Inbound: "hx-in-agent01", InboundUser: "slot-a", Chains: []string{"JP 02", "Agent 组"}, Upload: 10, Download: 20}
	dataplane.connections = []Connection{connection, opened}

	view, err := service.Usage(ctx, usage.Window15m)
	if err != nil {
		t.Fatal(err)
	}
	if view.Total != (usage.Counter{Up: 510, Down: 2020}) {
		t.Fatalf("total counts bytes from before the first sample: %+v", view.Total)
	}
	if len(view.Consumers) != 2 || view.Consumers[0].Kind != usage.KindApp || view.Consumers[0].Label != "firefox" {
		t.Fatalf("consumers %+v", view.Consumers)
	}
	if view.Consumers[0].Rate.Down != 1000 || view.Consumers[0].Connections != 1 {
		t.Fatalf("firefox live %+v", view.Consumers[0].Usage)
	}
	if view.Consumers[1].Kind != usage.KindService || view.Consumers[1].User != "slot-a" {
		t.Fatalf("listener consumer %+v", view.Consumers[1])
	}
	if len(view.Groups) != 3 {
		t.Fatalf("groups %+v", view.Groups)
	}
	selected := view.Groups[0]
	if selected.Name != "节点选择" || selected.Now != "HK 01" || selected.Health.Alive != 1 || selected.Health.Dead != 1 || selected.Bytes.Down != 2000 {
		t.Fatalf("节点选择 %+v", selected)
	}
	if empty := view.Groups[1]; empty.Name != "空组" || len(empty.Spark) != 15 || empty.Consumers == nil {
		t.Fatalf("an idle group must carry an empty, full-length usage: %+v", empty)
	}
	if extra := view.Groups[2]; extra.Name != "Agent 组" || extra.Bytes.Down != 20 {
		t.Fatalf("a group only the traffic knows: %+v", extra)
	}
}
