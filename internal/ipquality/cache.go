package ipquality

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrRateLimited is a provider answering 429, or one still in its penalty.
var ErrRateLimited = errors.New("rate limited")

// rateLimitPenalty is how long a provider rests after a 429.
const rateLimitPenalty = 10 * time.Minute

// Cache keeps reports by exit IP so nodes sharing an exit, and repeat
// probes inside TTL, cost one trace request instead of a full lookup.
type Cache struct {
	mu      sync.Mutex
	ttl     time.Duration
	limit   int
	entries map[string]Report
}

// NewCache holds at most limit reports, each for ttl.
func NewCache(ttl time.Duration, limit int) *Cache {
	return &Cache{ttl: ttl, limit: max(limit, 1), entries: map[string]Report{}}
}

// Get returns a fresh report for ip.
func (c *Cache) Get(ip string, now time.Time) (Report, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	report, ok := c.entries[ip]
	if !ok || now.Sub(report.At) >= c.ttl {
		return Report{}, false
	}
	return report, true
}

// Put stores report under its IP, dropping expired and then oldest entries
// past the limit.
func (c *Cache) Put(report Report, now time.Time) {
	if report.IP == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[report.IP] = report
	if len(c.entries) <= c.limit {
		return
	}
	for ip, entry := range c.entries {
		if now.Sub(entry.At) >= c.ttl {
			delete(c.entries, ip)
		}
	}
	for len(c.entries) > c.limit {
		oldest := ""
		for ip, entry := range c.entries {
			if oldest == "" || entry.At.Before(c.entries[oldest].At) {
				oldest = ip
			}
		}
		delete(c.entries, oldest)
	}
}

// Limiter spaces calls to each provider and rests one after a 429.
type Limiter struct {
	mu      sync.Mutex
	now     func() time.Time
	sleep   func(context.Context, time.Duration) error
	next    map[string]time.Time
	resting map[string]time.Time
}

func NewLimiter(now func() time.Time) *Limiter {
	return &Limiter{now: now, sleep: sleep, next: map[string]time.Time{}, resting: map[string]time.Time{}}
}

func sleep(ctx context.Context, wait time.Duration) error {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Wait blocks until name may be called again, or fails while it rests.
func (l *Limiter) Wait(ctx context.Context, name string, interval time.Duration) error {
	l.mu.Lock()
	now := l.now()
	if until, ok := l.resting[name]; ok && now.Before(until) {
		l.mu.Unlock()
		return ErrRateLimited
	}
	at := l.next[name]
	if at.Before(now) {
		at = now
	}
	l.next[name] = at.Add(interval)
	l.mu.Unlock()
	if wait := at.Sub(now); wait > 0 {
		return l.sleep(ctx, wait)
	}
	return nil
}

// Rest stops calls to name for the penalty.
func (l *Limiter) Rest(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.resting[name] = l.now().Add(rateLimitPenalty)
}
