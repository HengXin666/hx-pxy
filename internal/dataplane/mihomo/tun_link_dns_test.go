package mihomo

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeLinkDNSRunner struct {
	mu    sync.Mutex
	calls [][]string
	fail  bool
	index int
}

func (f *fakeLinkDNSRunner) keeper() *tunLinkDNS {
	k := newTUNLinkDNS([]string{"/usr/bin/setpriv", "--no-new-privs", "--", "/data/bin/hx-pxyd", "tun-dns"}, managedTUNDevice, nil)
	k.run = func(_ context.Context, argv []string) ([]byte, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls = append(f.calls, argv)
		if f.fail {
			return []byte("Interactive authentication required."), errors.New("exit status 1")
		}
		return nil, nil
	}
	k.index = func(string) (int, error) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.index == 0 {
			return 0, errors.New("no such network interface")
		}
		return f.index, nil
	}
	return k
}

func (f *fakeLinkDNSRunner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// settle waits for the keeper's run loop to finish.
func settle(t *testing.T, k *tunLinkDNS) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		k.mu.Lock()
		busy := k.busy
		k.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("link DNS keeper did not settle")
}

func TestTUNLinkDNSRunsTheHelperOncePerLink(t *testing.T) {
	f := &fakeLinkDNSRunner{index: 41}
	k := f.keeper()
	defer k.close()

	k.kick()
	settle(t, k)
	k.kick() // same TUN link: resolved still has it
	settle(t, k)
	if f.count() != 1 {
		t.Fatalf("helper ran %d times for one link", f.count())
	}
	want := []string{"/usr/bin/setpriv", "--no-new-privs", "--", "/data/bin/hx-pxyd", "tun-dns", "hx-pxy-tun"}
	if !slices.Equal(f.calls[0], want) {
		t.Fatalf("helper argv %q", f.calls[0])
	}

	f.mu.Lock()
	f.index = 42 // TUN off and on again: a new link
	f.mu.Unlock()
	k.kick()
	settle(t, k)
	if f.count() != 2 {
		t.Fatalf("a new TUN link was not set: %d runs", f.count())
	}
}

func TestTUNLinkDNSRetriesAfterAFailureAndSkipsAMissingTUN(t *testing.T) {
	f := &fakeLinkDNSRunner{fail: true}
	k := f.keeper()
	defer k.close()

	k.kick() // no TUN yet
	settle(t, k)
	if f.count() != 0 {
		t.Fatal("helper ran without a TUN link")
	}
	f.mu.Lock()
	f.index = 7
	f.mu.Unlock()
	k.kick()
	settle(t, k)
	f.mu.Lock()
	f.fail = false
	f.mu.Unlock()
	k.kick() // the refused link is tried again on the next ready TUN
	settle(t, k)
	if f.count() != 2 {
		t.Fatalf("runs %d, want the failure and the retry", f.count())
	}
}

func TestTUNLinkDNSStopsOnClose(t *testing.T) {
	f := &fakeLinkDNSRunner{index: 3}
	k := f.keeper()
	release := make(chan struct{})
	k.run = func(ctx context.Context, _ []string) ([]byte, error) {
		close(release)
		<-ctx.Done() // a card nobody answers
		return nil, ctx.Err()
	}
	k.kick()
	<-release
	done := make(chan struct{})
	go func() { k.close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("close did not cancel the helper")
	}
	k.kick() // after close: nothing starts
	k.mu.Lock()
	busy := k.busy
	k.mu.Unlock()
	if busy {
		t.Fatal("kick after close started a run")
	}
}

func TestTUNLinkDNSEmptiesMihomoPATH(t *testing.T) {
	k := (&fakeLinkDNSRunner{}).keeper()
	defer k.close()
	got := k.environment([]string{"HOME=/home/hx", "PATH=/usr/local/bin:/usr/bin", "GOMAXPROCS=4"})
	if !slices.Equal(got, []string{"HOME=/home/hx", "GOMAXPROCS=4", "PATH="}) {
		t.Fatalf("environment %q", got)
	}
	var none *tunLinkDNS
	if got := none.environment([]string{"PATH=/usr/bin"}); strings.Join(got, ",") != "PATH=/usr/bin" {
		t.Fatalf("without the option PATH changed: %q", got)
	}
}
