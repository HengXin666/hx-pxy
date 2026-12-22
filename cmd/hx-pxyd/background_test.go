package main

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func TestSuperviseBackgroundRestartsTaskUntilCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls atomic.Int32
	blocking := make(chan struct{})
	task := func(ctx context.Context) error {
		if calls.Add(1) <= 2 {
			panic("boom")
		}
		close(blocking)
		<-ctx.Done()
		return nil
	}
	policy := backgroundRestart{initial: time.Millisecond, max: 4 * time.Millisecond, healthy: time.Minute}
	done := make(chan error, 1)
	go func() {
		done <- superviseBackground(ctx, slog.New(slog.NewTextHandler(io.Discard, nil)), "flaky", task, policy)
	}()

	select {
	case <-blocking:
	case err := <-done:
		t.Fatalf("supervisor returned before cancel: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatalf("task not restarted after panics, calls=%d", calls.Load())
	}
	select {
	case err := <-done:
		t.Fatalf("supervisor returned while ctx live: %v", err)
	case <-time.After(20 * time.Millisecond):
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("supervisor error after cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("supervisor did not return after cancel")
	}
	if got := calls.Load(); got != 3 {
		t.Fatalf("task invoked %d times, want 3", got)
	}
}
