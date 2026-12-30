package ipaudit

import (
	"context"
	"testing"
	"time"
)

// Keyless sources are spaced per exit, so two exits never wait on each
// other; a source called with the owner's key is spaced across exits
func TestLimiterSpacesKeylessSourcesPerExit(t *testing.T) {
	now := testClock
	limiter := NewLimiter(func() time.Time { return now })
	var waited []time.Duration
	limiter.sleep = func(_ context.Context, wait time.Duration) error { waited = append(waited, wait); return nil }
	for _, ip := range []string{"203.0.113.1", "203.0.113.2"} {
		if err := limiter.Wait(context.Background(), limiterKey("ip-api", Env{IP: ip}), time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if len(waited) != 0 {
		t.Fatalf("keyless calls from two exits waited %v", waited)
	}
	keys := Keys{IPInfo: "k"}
	for _, ip := range []string{"203.0.113.1", "203.0.113.2"} {
		if err := limiter.Wait(context.Background(), limiterKey("ipinfo", Env{IP: ip, Keys: keys}), time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if len(waited) != 1 || waited[0] != time.Second {
		t.Fatalf("keyed calls waited %v, want one second for the second exit", waited)
	}
	limiter.Rest(limiterKey("ip-api", Env{IP: "203.0.113.1"}))
	if err := limiter.Wait(context.Background(), limiterKey("ip-api", Env{IP: "203.0.113.2"}), time.Second); err != nil {
		t.Fatalf("a 429 on one exit must not rest the others: %v", err)
	}
	for i := range limiterPrune + 1 {
		_ = limiter.Wait(context.Background(), limiterKey("ip-api", Env{IP: string(rune(i))}), 0)
	}
	now = now.Add(time.Hour)
	_ = limiter.Wait(context.Background(), "fresh", 0)
	if len(limiter.next) > 2 {
		t.Fatalf("limiter kept %d keys after they expired", len(limiter.next))
	}
}
