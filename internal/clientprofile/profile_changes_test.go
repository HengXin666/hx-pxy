package clientprofile

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

func nodesDoc(names ...string) string {
	var b strings.Builder
	b.WriteString("proxies:\n")
	for _, name := range names {
		fmt.Fprintf(&b, "  - {name: %q, type: ss, server: 192.0.2.1, port: 8388, cipher: aes-128-gcm, password: x}\n", name)
	}
	b.WriteString("rules: [MATCH,DIRECT]\n")
	return b.String()
}

func TestDiffProfileNodesCountsAndCapsNames(t *testing.T) {
	before := []string{"keep", "gone-1", "gone-2"}
	after := []string{"keep"}
	for i := 0; i < 12; i++ {
		after = append(after, fmt.Sprintf("new-%02d", i))
	}
	at := time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)
	got := diffProfileNodes([]byte(nodesDoc(before...)), []byte(nodesDoc(after...)), at)
	if got.Nodes != 13 || got.Added != 12 || got.Removed != 2 || !got.At.Equal(at) {
		t.Fatalf("change %+v", got)
	}
	if len(got.AddedNames) != maxChangeNames || got.AddedNames[0] != "new-00" {
		t.Fatalf("added names %v", got.AddedNames)
	}
	if !reflect.DeepEqual(got.RemovedNames, []string{"gone-1", "gone-2"}) {
		t.Fatalf("removed names %v", got.RemovedNames)
	}
	if empty := diffProfileNodes([]byte("not: [yaml"), []byte("rules: []\n"), at); empty.Nodes != 0 || empty.Added != 0 {
		t.Fatalf("unreadable documents %+v", empty)
	}
}

func TestRefreshRecordsTheChangeForTheBoard(t *testing.T) {
	fetcher := &scriptedFetcher{}
	service, id, _ := newRemoteProfile(t, fetcher, time.Now)
	fetcher.direct = answer(nodesDoc("a", "b"))
	if _, err := service.RefreshProfile(context.Background(), id, nil); err != nil {
		t.Fatal(err)
	}
	fetcher.direct = answer(nodesDoc("b", "c", "d"))
	if _, err := service.RefreshProfile(context.Background(), id, nil); err != nil {
		t.Fatal(err)
	}
	view, err := service.BoardGroups(context.Background(), nil, "1h")
	if err != nil {
		t.Fatal(err)
	}
	if view.Subscription == nil || view.Subscription.LastChange == nil {
		t.Fatalf("subscription %+v", view.Subscription)
	}
	change := view.Subscription.LastChange
	if change.Nodes != 3 || change.Added != 2 || change.Removed != 1 || change.RemovedNames[0] != "a" {
		t.Fatalf("change %+v", change)
	}
	fetcher.direct = refuse("timeout")
	fetcher.viaProxy = refuse("timeout")
	if _, err := service.RefreshProfile(context.Background(), id, nil); err != nil {
		t.Fatal(err)
	}
	if view, _ := service.BoardGroups(context.Background(), nil, "1h"); view.Subscription.LastChange.Added != 2 {
		t.Fatalf("a failed refresh replaced the change: %+v", view.Subscription.LastChange)
	}
}
