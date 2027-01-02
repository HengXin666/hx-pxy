package switchclose

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"
)

type fakeSource struct {
	nows  map[string]string
	names map[string]bool
}

func (f *fakeSource) AutoGroupNows(context.Context) (map[string]string, error) {
	return maps.Clone(f.nows), nil
}

func (f *fakeSource) ProxyNames(context.Context) (map[string]bool, error) { return f.names, nil }

func TestWatcherClosesBehindAutomaticChange(t *testing.T) {
	controller := &fakeController{table: []Conn{
		conn("old", 443, time.Second, 1, "n1", "auto"),
		conn("new", 443, time.Second, 1, "n2", "auto"),
	}}
	source := &fakeSource{nows: map[string]string{"auto": "n1"}}
	watcher := NewWatcher(newTestCloser(controller, ModeAll), source, time.Minute)
	watcher.Poll(context.Background())
	if len(controller.closed) != 0 {
		t.Fatal("the first poll only remembers where groups are")
	}
	source.nows["auto"] = "n2"
	watcher.Poll(context.Background())
	if got := controller.closedIDs(); !slices.Equal(got, []string{"old"}) {
		t.Fatalf("closed %v, want the connection on the member url-test left", got)
	}
	controller.closed = nil
	watcher.Poll(context.Background())
	if len(controller.closed) != 0 {
		t.Fatal("no change, nothing closed")
	}
}

func TestWatcherBoundsClosesPerPoll(t *testing.T) {
	controller := &fakeController{}
	source := &fakeSource{nows: map[string]string{}}
	for index := range maxChangesPerPoll + 3 {
		source.nows[fmt.Sprintf("g%02d", index)] = "a"
	}
	watcher := NewWatcher(newTestCloser(controller, ModeAll), source, time.Minute)
	watcher.Poll(context.Background())
	for group := range source.nows {
		source.nows[group] = "b"
	}
	watcher.Poll(context.Background())
	if controller.reads != maxChangesPerPoll {
		t.Fatalf("poll started %d closes, want at most %d", controller.reads, maxChangesPerPoll)
	}
	watcher.Poll(context.Background())
	if controller.reads != maxChangesPerPoll+3 {
		t.Fatalf("the changes left over close on the next poll: %d reads", controller.reads)
	}
}

func TestWatcherSweepAfterApply(t *testing.T) {
	controller := &fakeController{table: []Conn{conn("orphan", 443, time.Second, 1, "removed", "G")}}
	source := &fakeSource{nows: map[string]string{}, names: map[string]bool{"G": true}}
	watcher := NewWatcher(newTestCloser(controller, ModeSmart), source, time.Minute)
	watcher.Sweep(context.Background())
	if got := controller.closedIDs(); !slices.Equal(got, []string{"orphan"}) {
		t.Fatalf("closed %v", got)
	}
	controller.closed = nil
	source.names = map[string]bool{}
	watcher.Sweep(context.Background())
	if len(controller.closed) != 0 {
		t.Fatal("an empty proxy list is a data plane not loaded, not every proxy removed")
	}
}

func TestWatcherRunStopsAndSweepsOnApplied(t *testing.T) {
	controller := &fakeController{table: []Conn{conn("orphan", 443, time.Second, 1, "removed", "G")}}
	source := &fakeSource{nows: map[string]string{}, names: map[string]bool{"G": true}}
	watcher := NewWatcher(newTestCloser(controller, ModeAll), source, time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = watcher.Run(ctx); close(done) }()
	watcher.Applied()
	watcher.Applied() // coalesces, never blocks
	deadline := time.After(2 * time.Second)
	for len(controller.closedIDs()) == 0 {
		select {
		case <-deadline:
			t.Fatal("applied signal did not sweep")
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	<-done
}
