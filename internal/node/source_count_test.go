package node

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/nodeparse"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
	"github.com/HengXin666/hx-pxy/internal/subscription"
)

func TestCountBySourceAndSourceFilter(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	database, err := store.Open(ctx, filepath.Join(directory, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	subscriptions, err := subscription.NewService(database, box,
		subscription.WithRefresh(subscription.NewDefaultSourceLoader(), filepath.Join(directory, "snapshots")),
		subscription.WithParser(nodeparse.Parse))
	if err != nil {
		t.Fatal(err)
	}
	add := func(name, inline string) string {
		created, err := subscriptions.Create(ctx, subscription.CreateRequest{
			Name: name, SourceType: subscription.SourceInline, SourceConfig: subscription.SourceConfig{Inline: inline},
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := subscriptions.Refresh(ctx, created.ID); err != nil {
			t.Fatal(err)
		}
		return created.ID
	}
	pool := add("pool", "socks5://192.0.2.1:1080#a\nsocks5://192.0.2.2:1080#b\nsocks5://192.0.2.3:1080#c")
	manual := add("manual", "socks5://192.0.2.9:1080#m")

	service, err := NewService(database)
	if err != nil {
		t.Fatal(err)
	}
	counts, err := service.CountBySource(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, count := range counts {
		got[count.SourceID] = count.Total
		if count.States["candidate"] != count.Total {
			t.Fatalf("fresh nodes are candidates: %+v", count)
		}
	}
	if len(got) != 2 || got[pool] != 3 || got[manual] != 1 {
		t.Fatalf("counts = %v", got)
	}
	page, err := service.List(ctx, Filter{SourceID: pool, Limit: 2, SkipHealthChecks: true})
	if err != nil || len(page) != 2 {
		t.Fatalf("pool page = (%d, %v)", len(page), err)
	}
	total, err := service.Count(ctx, Filter{SourceID: manual})
	if err != nil || total != 1 {
		t.Fatalf("manual total = (%d, %v)", total, err)
	}
}
