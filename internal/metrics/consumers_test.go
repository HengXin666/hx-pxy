package metrics

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

func listenerConnection(id, listenerID, process, path, source string) Connection {
	return Connection{
		ID:        id,
		Detail:    ConnectionDetail{Process: process, ProcessPath: path, SourceIP: source},
		Resources: []Resource{{Type: store.TrafficResourceListener, ID: listenerID}, {Type: store.TrafficResourceListener, ID: "carrier"}},
	}
}

func TestCollectRemembersWhoUsesEachListener(t *testing.T) {
	source := &fakeSource{snapshot: RuntimeSnapshot{Connections: []Connection{
		listenerConnection("c1", "svc-a", "curl", "/usr/bin/curl", "127.0.0.1"),
		listenerConnection("c2", "svc-a", "curl", "/usr/bin/curl", "127.0.0.1"),
		listenerConnection("c3", "svc-b", "", "", "192.168.1.20"),
		{ID: "c4", Detail: ConnectionDetail{Process: "firefox"}, Resources: []Resource{{Type: store.TrafficResourceNode, ID: "n1"}}},
	}}}
	service, err := NewService(&fakeRepository{}, source, nil, Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	source.snapshot.Connections = source.snapshot.Connections[:1] // c2 closed, c1 still open
	if err := service.Collect(context.Background()); err != nil {
		t.Fatal(err)
	}
	got := service.ListenerConsumers()
	a := got["svc-a"]
	if len(a) != 1 || a[0].ProcessPath != "/usr/bin/curl" || a[0].Connections != 2 || a[0].Active != 1 {
		t.Fatalf("svc-a consumers = %+v", a)
	}
	b := got["svc-b"]
	if len(b) != 1 || b[0].Key != "ip:192.168.1.20" || b[0].SourceIP != "192.168.1.20" || b[0].Active != 0 {
		t.Fatalf("svc-b consumers = %+v", b)
	}
	if len(got["carrier"]) != 2 {
		t.Fatalf("the shared port sees both programs: %+v", got["carrier"])
	}
	if _, node := got["n1"]; node {
		t.Fatal("only listeners keep consumers")
	}
}

func TestListenerConsumersAreBounded(t *testing.T) {
	book := consumerBook{}
	start := time.Unix(1_700_000_000, 0)
	for i := 0; i < maxConsumersPerListener+4; i++ {
		book.observe(listenerConnection(fmt.Sprint(i), "svc", fmt.Sprintf("p%d", i), "", ""), true, start.Add(time.Duration(i)*time.Second))
	}
	if len(book["svc"]) != maxConsumersPerListener {
		t.Fatalf("%d consumers kept", len(book["svc"]))
	}
	if book["svc"]["p0"] != nil || book["svc"]["p19"] == nil {
		t.Fatal("the least recently seen program must go first")
	}
}
