package store

import (
	"context"
	"testing"
	"time"
)

func TestClientSpeedKeepsBoundedHistoryAndLatest(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openTestStore(t)
	base := time.Date(2027, time.January, 2, 0, 0, 0, 0, time.UTC)
	for i := 0; i < ClientSpeedHistoryPerNode+3; i++ {
		// a whole second and a fractional one must still order by time
		at := base.Add(time.Duration(i) * 1500 * time.Millisecond)
		if err := database.PutClientSpeed(ctx, ClientSpeedRecord{Node: "JP 01", Source: "auto", TestedAt: at,
			TotalBytes: 1000, MedianBps: float64(i), VideoBand: "720p", Destinations: "[]"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.PutClientSpeed(ctx, ClientSpeedRecord{Node: "US 01", Source: "manual", TestedAt: base,
		TotalBytes: 5000, MedianBps: 9, VideoBand: "4k", Destinations: "[]"}); err != nil {
		t.Fatal(err)
	}
	history, err := database.ListClientSpeedHistory(ctx, "JP 01")
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != ClientSpeedHistoryPerNode {
		t.Fatalf("history = %d rows, want %d", len(history), ClientSpeedHistoryPerNode)
	}
	if history[0].MedianBps != float64(ClientSpeedHistoryPerNode+2) || history[0].Destinations != "[]" {
		t.Fatalf("newest = %+v", history[0])
	}
	latest, err := database.ListLatestClientSpeeds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(latest) != 2 || latest[0].Node != "JP 01" || latest[0].MedianBps != float64(ClientSpeedHistoryPerNode+2) || latest[1].VideoBand != "4k" {
		t.Fatalf("latest = %+v", latest)
	}
	auto, err := database.ClientSpeedBytesSince(ctx, "auto", base.Add(3*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	// the ten rows that survive the prune are all after 3s
	if auto != 10*1000 {
		t.Fatalf("auto bytes = %d", auto)
	}
	manual, _ := database.ClientSpeedBytesSince(ctx, "manual", base)
	if manual != 5000 {
		t.Fatalf("manual bytes = %d", manual)
	}
}
