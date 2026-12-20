package main

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

type recordingFollower struct {
	mu   sync.Mutex
	seen []bool
}

func (r *recordingFollower) FollowDataPlane(_ context.Context, serving bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.seen = append(r.seen, serving)
	return nil
}

func (r *recordingFollower) last() (bool, int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.seen) == 0 {
		return false, 0
	}
	return r.seen[len(r.seen)-1], len(r.seen)
}

// The hook never blocks, and the follower acts on the latest state, also
// for a change observed before it started (the first Apply runs after start
// in main, but a supervisor tick could come first).
func TestServingFollowerFollowsTheLatestState(t *testing.T) {
	target := &recordingFollower{}
	follower := newServingFollower(target, slog.New(slog.NewTextHandler(io.Discard, nil)))
	follower.observe(true)
	follower.observe(false)
	follower.start()
	defer follower.stop()
	waitFor(t, func() bool { serving, n := target.last(); return n > 0 && !serving })

	follower.observe(true)
	waitFor(t, func() bool { serving, _ := target.last(); return serving })
}

func waitFor(t *testing.T, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !done() {
		if time.Now().After(deadline) {
			t.Fatal("follower did not act in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
