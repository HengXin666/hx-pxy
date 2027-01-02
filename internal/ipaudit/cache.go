package ipaudit

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// ErrRateLimited is a source answering 429, or one still resting after it
var ErrRateLimited = errors.New("rate limited")

// ErrQuotaExhausted is a keyed source whose daily quota is spent, by our
// own cap or by the provider's answer; it rests until the next UTC day
var ErrQuotaExhausted = fmt.Errorf("daily quota exhausted: %w", ErrRateLimited)

// ErrNoKey is a source that needs a key the owner has not set
var ErrNoKey = errors.New("no key")

// rateLimitPenalty is how long a source rests after a 429
const rateLimitPenalty = 10 * time.Minute

// Cache keeps reports by exit IP so nodes sharing an exit, and repeat
// audits inside TTL, cost one trace request instead of a full audit
type Cache struct {
	mu      sync.Mutex
	ttl     time.Duration
	limit   int
	entries map[string]Report
}

// NewCache holds at most limit reports, each for ttl
func NewCache(ttl time.Duration, limit int) *Cache {
	return &Cache{ttl: ttl, limit: max(limit, 1), entries: map[string]Report{}}
}

// Get returns a fresh report for ip
func (c *Cache) Get(ip string, now time.Time) (Report, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	report, ok := c.entries[ip]
	if !ok || now.Sub(report.CheckedAt) >= c.ttl {
		return Report{}, false
	}
	return report, true
}

// Peek returns the report of ip at any age
func (c *Cache) Peek(ip string) (Report, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	report, ok := c.entries[ip]
	return report, ok
}

// Put stores report under its IP, dropping expired and then oldest entries
// past the limit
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
		if now.Sub(entry.CheckedAt) >= c.ttl {
			delete(c.entries, ip)
		}
	}
	for len(c.entries) > c.limit {
		oldest := ""
		for ip, entry := range c.entries {
			if oldest == "" || entry.CheckedAt.Before(c.entries[oldest].CheckedAt) {
				oldest = ip
			}
		}
		delete(c.entries, oldest)
	}
}

// Limiter spaces calls to each source and rests one after a 429. Keyless
// quotas count per caller IP, which is the node's exit, so the spacing is
// politeness across a batch rather than a quota guard
type Limiter struct {
	mu      sync.Mutex
	now     func() time.Time
	sleep   func(context.Context, time.Duration) error
	next    map[string]time.Time
	resting map[string]time.Time
	daily   map[string]dayCount
}

// dayCount is how many calls one keyed source made on one UTC day
type dayCount struct {
	day   string
	count int
}

func NewLimiter(now func() time.Time) *Limiter {
	return &Limiter{now: now, sleep: sleep, next: map[string]time.Time{}, resting: map[string]time.Time{},
		daily: map[string]dayCount{}}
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

// Wait blocks until name may be called again, or fails while it rests
func (l *Limiter) Wait(ctx context.Context, name string, interval time.Duration) error {
	l.mu.Lock()
	now := l.now()
	if until, ok := l.resting[name]; ok && now.Before(until) {
		l.mu.Unlock()
		return ErrRateLimited
	}
	if len(l.next) > limiterPrune {
		l.prune(now)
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

// limiterPrune is how many keys the limiter keeps before it drops the
// ones whose spacing and rest are over; keys are per source and exit
const limiterPrune = 4096

func (l *Limiter) prune(now time.Time) {
	for name, at := range l.next {
		if at.Before(now) && !now.Before(l.resting[name]) {
			delete(l.next, name)
			delete(l.resting, name)
		}
	}
}

// Rest stops calls to name for the penalty
func (l *Limiter) Rest(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.resting[name] = l.now().Add(rateLimitPenalty)
}

// Spend counts one call to name against a per-UTC-day cap, the free tier
// of a keyed source; past the cap it fails until the next UTC day. A cap
// of 0 or less is no cap
func (l *Limiter) Spend(name string, cap int) error {
	if cap <= 0 {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	day := l.now().UTC().Format(time.DateOnly)
	used := l.daily[name]
	if used.day != day {
		used = dayCount{day: day}
	}
	if used.count >= cap {
		return ErrQuotaExhausted
	}
	used.count++
	l.daily[name] = used
	return nil
}

// RestDay stops calls to name until the next UTC midnight, when daily
// quotas renew
func (l *Limiter) RestDay(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now().UTC()
	l.resting[name] = time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
}
