package switchclose

import (
	"context"
	"maps"
	"sort"
	"time"
)

// Source is what the watcher reads from the data plane.
type Source interface {
	// AutoGroupNows answers the member each url-test / fallback group is on.
	AutoGroupNows(ctx context.Context) (map[string]string, error)
	// ProxyNames answers every proxy and group the running configuration has.
	ProxyNames(ctx context.Context) (map[string]bool, error)
}

const (
	// DefaultWatchEvery is how often the watcher polls the automatic groups.
	DefaultWatchEvery = 30 * time.Second
	// maxChangesPerPoll bounds the closes one poll starts; the rest wait
	// for the next poll (their change is still there to see).
	maxChangesPerPoll = 8
	watchReadTimeout  = 10 * time.Second
)

// Watcher is the one goroutine that notices exit changes nobody asked for: a
// url-test or fallback group moving to another member on its own (Mihomo
// closes nothing then), and an apply that removed nodes with connections
// still on them. Both go through the Closer. Run is its only loop.
type Watcher struct {
	closer  *Closer
	source  Source
	every   time.Duration
	applied chan struct{} // holds at most one pending signal
	last    map[string]string
}

// NewWatcher polls source every interval (DefaultWatchEvery when zero).
func NewWatcher(closer *Closer, source Source, every time.Duration) *Watcher {
	if every <= 0 {
		every = DefaultWatchEvery
	}
	return &Watcher{closer: closer, source: source, every: every, applied: make(chan struct{}, 1)}
}

// Applied tells the watcher a configuration was applied; it never blocks, and
// a burst of applies coalesces into one sweep.
func (w *Watcher) Applied() {
	if w == nil {
		return
	}
	select {
	case w.applied <- struct{}{}:
	default:
	}
}

// Run polls until ctx ends.
func (w *Watcher) Run(ctx context.Context) error {
	ticker := time.NewTicker(w.every)
	defer ticker.Stop()
	w.Poll(ctx)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			w.Poll(ctx)
		case <-w.applied:
			w.Sweep(ctx)
			w.Poll(ctx)
		}
	}
}

// Poll reads the automatic groups once and closes behind each group whose
// member changed since the last poll. The first poll, a group first seen,
// and every poll while the mode is off only remember where groups are.
// Only Run calls it (tests call it directly).
func (w *Watcher) Poll(ctx context.Context) {
	if w.closer.Mode(ctx) == ModeOff {
		w.last = nil
		return
	}
	readCtx, cancel := context.WithTimeout(ctx, watchReadTimeout)
	nows, err := w.source.AutoGroupNows(readCtx)
	cancel()
	if err != nil {
		return
	}
	previous := w.last
	w.last = maps.Clone(nows)
	groups := make([]string, 0, len(nows))
	for group := range nows {
		groups = append(groups, group)
	}
	sort.Strings(groups)
	started := 0
	for _, group := range groups {
		before, seen := previous[group]
		if !seen || before == nows[group] || before == "" {
			continue
		}
		if started == maxChangesPerPoll {
			w.last[group] = before // seen again next poll
			continue
		}
		started++
		w.closer.AfterSwitch(ctx, Switch{Group: group, Previous: before, Next: nows[group], Reason: ReasonAuto})
	}
}

// Sweep closes the connections on proxies the running configuration no
// longer has.
func (w *Watcher) Sweep(ctx context.Context) {
	if w.closer.Mode(ctx) == ModeOff {
		return
	}
	readCtx, cancel := context.WithTimeout(ctx, watchReadTimeout)
	names, err := w.source.ProxyNames(readCtx)
	cancel()
	if err != nil || len(names) == 0 {
		return // an empty answer is a data plane not loaded yet, not "every proxy removed"
	}
	w.closer.CloseRemoved(ctx, func(name string) bool { return names[name] })
}
