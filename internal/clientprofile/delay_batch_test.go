package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestProxyDelaysRunsBoundedConcurrently(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	var inFlight, peak atomic.Int32
	dataplane.proxyDelayHook = func(ctx context.Context, proxy string) (int, error) {
		now := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			old := peak.Load()
			if now <= old || peak.CompareAndSwap(old, now) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		return len(proxy), nil
	}
	names := make([]string, 640)
	for index := range names {
		names[index] = fmt.Sprintf("node-%03d", index)
	}
	started := time.Now()
	got := map[string]int{}
	err := service.ProxyDelays(context.Background(), DelayBatchRequest{Names: append(names, names[0])}, func(result DelayBatchResult) error {
		if _, dup := got[result.Name]; dup {
			t.Errorf("%s answered twice", result.Name)
		}
		got[result.Name] = result.Delay
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(names) {
		t.Fatalf("answered %d of %d", len(got), len(names))
	}
	if got["node-007"] != len("node-007") {
		t.Fatalf("node-007 = %d", got["node-007"])
	}
	if peak.Load() > DelayBatchConcurrency {
		t.Fatalf("peak in flight %d > %d", peak.Load(), DelayBatchConcurrency)
	}
	// 640 tests of 20 ms one after another take 12.8 s; the pool takes about 10 rounds
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("took %s, the tests did not run concurrently", elapsed)
	}
}

func TestProxyDelaysSharesTheBoundAcrossBatches(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	var inFlight, peak atomic.Int32
	dataplane.proxyDelayHook = func(context.Context, string) (int, error) {
		now := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			old := peak.Load()
			if now <= old || peak.CompareAndSwap(old, now) {
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
		return 1, nil
	}
	var batches sync.WaitGroup
	for batch := range 3 {
		names := make([]string, 200)
		for index := range names {
			names[index] = fmt.Sprintf("b%d-%d", batch, index)
		}
		batches.Add(1)
		go func() {
			defer batches.Done()
			if err := service.ProxyDelays(context.Background(), DelayBatchRequest{Names: names}, func(DelayBatchResult) error { return nil }); err != nil {
				t.Error(err)
			}
		}()
	}
	batches.Wait()
	if peak.Load() > DelayBatchConcurrency {
		t.Fatalf("peak in flight %d > %d across batches", peak.Load(), DelayBatchConcurrency)
	}
}

func TestProxyDelaysStopsWhenTheCallerGoes(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	var calls atomic.Int32
	dataplane.proxyDelayHook = func(ctx context.Context, _ string) (int, error) {
		calls.Add(1)
		<-ctx.Done()
		return 0, nil
	}
	names := make([]string, 1000)
	for index := range names {
		names[index] = fmt.Sprintf("n%d", index)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- service.ProxyDelays(ctx, DelayBatchRequest{Names: names}, func(DelayBatchResult) error { return nil })
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the batch kept running after its caller went")
	}
	if calls.Load() > DelayBatchConcurrency {
		t.Fatalf("started %d tests after the cancel", calls.Load())
	}
	if held := len(service.delays.fast) + len(service.delays.slow); held != 0 {
		t.Fatalf("%d slots still held", held)
	}
}

func TestProxyDelaysStopsOnADeadDataplane(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	down := errors.New("mihomo is not running")
	dataplane.proxyDelayHook = func(context.Context, string) (int, error) { return 0, down }
	err := service.ProxyDelays(context.Background(), DelayBatchRequest{Names: []string{"a", "b", "c"}}, func(DelayBatchResult) error {
		t.Error("no result is a measurement when the data plane is down")
		return nil
	})
	if !errors.Is(err, down) {
		t.Fatalf("err = %v, want the data plane error", err)
	}
}

func TestProxyDelaysValidatesNames(t *testing.T) {
	service, _, _ := newTestService(t)
	for _, names := range [][]string{nil, {"a", " "}, make([]string, MaxDelayBatch+1)} {
		err := service.ProxyDelays(context.Background(), DelayBatchRequest{Names: names}, func(DelayBatchResult) error { return nil })
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%d names: err = %v, want invalid", len(names), err)
		}
	}
}

func TestProxyDelaysSlowTestsLeaveTheFastSlots(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	previous := delaySlowAfter
	delaySlowAfter = 30 * time.Millisecond
	t.Cleanup(func() { delaySlowAfter = previous })
	var inFlight, peak atomic.Int32
	dataplane.proxyDelayHook = func(_ context.Context, proxy string) (int, error) {
		now := inFlight.Add(1)
		defer inFlight.Add(-1)
		for {
			old := peak.Load()
			if now <= old || peak.CompareAndSwap(old, now) {
				break
			}
		}
		if proxy[0] == 'd' {
			time.Sleep(400 * time.Millisecond) // a dead node waits out its timeout
			return 0, nil
		}
		time.Sleep(5 * time.Millisecond)
		return 1, nil
	}
	var names []string
	for index := range 2 * DelayBatchConcurrency {
		names = append(names, fmt.Sprintf("dead-%d", index))
	}
	for index := range 200 {
		names = append(names, fmt.Sprintf("live-%d", index))
	}
	var mu sync.Mutex
	var order []string
	err := service.ProxyDelays(context.Background(), DelayBatchRequest{Names: names}, func(result DelayBatchResult) error {
		mu.Lock()
		order = append(order, result.Name)
		mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != len(names) {
		t.Fatalf("answered %d of %d", len(order), len(names))
	}
	// every live node answers before the dead ones that were queued ahead of it
	for index, name := range order[:200] {
		if name[0] != 'l' {
			t.Fatalf("answer %d is %s: the dead nodes held the slots the live ones needed", index, name)
		}
	}
	if peak.Load() > DelayBatchConcurrency+DelaySlowConcurrency {
		t.Fatalf("peak in flight %d > %d", peak.Load(), DelayBatchConcurrency+DelaySlowConcurrency)
	}
	if held := len(service.delays.fast) + len(service.delays.slow); held != 0 {
		t.Fatalf("%d slots still held", held)
	}
}
