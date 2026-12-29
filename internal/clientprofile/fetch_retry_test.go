package clientprofile

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

// scriptedFetcher answers the direct and the proxied download separately.
type scriptedFetcher struct {
	mu         sync.Mutex
	direct     func() (Fetched, error)
	viaProxy   func() (Fetched, error)
	directHits int
	proxyHits  []string
}

func (f *scriptedFetcher) Fetch(context.Context, string) (Fetched, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.directHits++
	return f.direct()
}

func (f *scriptedFetcher) FetchVia(_ context.Context, _ string, proxy string) (Fetched, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.proxyHits = append(f.proxyHits, proxy)
	return f.viaProxy()
}

func (f *scriptedFetcher) attempts() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.directHits
}

func answer(content string) func() (Fetched, error) {
	return func() (Fetched, error) { return Fetched{Content: []byte(content)}, nil }
}

func refuse(reason string) func() (Fetched, error) {
	return func() (Fetched, error) { return Fetched{}, errors.New(reason) }
}

const (
	remoteV1 = "rules: [MATCH,DIRECT]\n"
	remoteV2 = "rules: [MATCH,REJECT]\n"
)

// newRemoteProfile creates and activates a remote profile and points the
// fetch listener at a loopback port that answers.
func newRemoteProfile(t *testing.T, fetcher *scriptedFetcher, now func() time.Time) (*Service, string, string) {
	t.Helper()
	fetcher.direct = answer(remoteV1)
	service, _, _ := newTestService(t, WithFetcher(fetcher), WithClock(now))
	ctx := context.Background()
	view, err := service.CreateProfile(ctx, CreateProfileRequest{Name: "r", Type: "remote", URL: "https://example.com/sub", AutoUpdateMinutes: intPtr(60)}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.ActivateProfile(ctx, view.ID, nil); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			_ = connection.Close()
		}
	}()
	port := listener.Addr().(*net.TCPAddr).Port
	if err := service.updateSettings(ctx, nil, func(next *Settings) error {
		next.Ports.Fetch = port
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	return service, view.ID, listener.Addr().String()
}

func TestRefreshFallsBackToTheFetchGroup(t *testing.T) {
	fetcher := &scriptedFetcher{}
	service, id, address := newRemoteProfile(t, fetcher, time.Now)
	fetcher.direct, fetcher.viaProxy = refuse("connection reset"), answer(remoteV2)
	view, err := service.RefreshProfile(context.Background(), id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.LastError != "" {
		t.Fatalf("lastError = %q, want the proxied download to count", view.LastError)
	}
	profile, err := service.profile(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if string(profile.Content) != remoteV2 {
		t.Fatalf("content = %q, want the proxied download", profile.Content)
	}
	if len(fetcher.proxyHits) != 1 || fetcher.proxyHits[0] != address {
		t.Fatalf("proxied through %v, want [%s]", fetcher.proxyHits, address)
	}
}

func TestRefreshKeepsContentWhenBothPathsFail(t *testing.T) {
	fetcher := &scriptedFetcher{}
	service, id, _ := newRemoteProfile(t, fetcher, time.Now)
	fetcher.direct, fetcher.viaProxy = refuse("timeout"), refuse("no node answers")
	view, err := service.RefreshProfile(context.Background(), id, nil)
	if err != nil {
		t.Fatal(err)
	}
	if view.LastError == "" {
		t.Fatal("lastError is empty after both downloads failed")
	}
	profile, _ := service.profile(context.Background(), id)
	if string(profile.Content) != remoteV1 {
		t.Fatalf("content = %q, want the previous content kept", profile.Content)
	}
}

// TestAutoUpdateBacksOffThenReturnsToTheInterval: failures retry after 1, 5
// and 15 minutes instead of the 60-minute interval; a success goes back to
// the interval.
func TestAutoUpdateBacksOffThenReturnsToTheInterval(t *testing.T) {
	var clockMu sync.Mutex
	current := time.Date(2026, 12, 20, 8, 0, 0, 0, time.UTC)
	now := func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return current
	}
	advance := func(step time.Duration) {
		clockMu.Lock()
		current = current.Add(step)
		clockMu.Unlock()
	}
	fetcher := &scriptedFetcher{}
	service, _, _ := newRemoteProfile(t, fetcher, now)
	fetcher.direct, fetcher.viaProxy = refuse("timeout"), refuse("no node answers")
	ctx := context.Background()
	state := newAutoUpdateState()
	attempts := fetcher.attempts()
	tick := func(step time.Duration, wantAttempt bool) {
		t.Helper()
		advance(step)
		service.refreshDue(ctx, state)
		got := fetcher.attempts() - attempts
		attempts = fetcher.attempts()
		if (got == 1) != wantAttempt {
			t.Fatalf("at %s: %d attempts, want attempt=%v", now().Format("15:04:05"), got, wantAttempt)
		}
	}
	tick(59*time.Minute, false)
	tick(time.Minute, true)     // interval reached: first failure
	tick(59*time.Second, false) // backoff 1 minute
	tick(time.Second, true)
	tick(5*time.Minute-time.Second, false)
	tick(time.Second, true)
	tick(15*time.Minute-time.Second, false)
	tick(time.Second, true)
	tick(59*time.Minute, false) // ladder spent: the interval
	fetcher.direct = answer(remoteV2)
	tick(time.Minute, true)
	tick(59*time.Minute, false) // success: back to the interval
	tick(time.Minute, true)
}
func intPtr(v int) *int { return &v }
