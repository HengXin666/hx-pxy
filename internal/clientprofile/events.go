package clientprofile

import (
	"errors"
	"sync"
	"sync/atomic"
)

// ErrTooManySubscribers bounds the number of open event streams.
var ErrTooManySubscribers = errors.New("too_many_streams")

const maxSubscribers = 32

// Subscription is one event stream's view of change signals. Each channel
// holds at most one pending signal: a burst of changes coalesces into one
// wake-up, and the reader always fetches the current state, so nothing is
// queued without bound (AGENTS.md §5).
type Subscription struct {
	State  <-chan struct{}
	Groups <-chan struct{}
	cancel func()
}

// Close stops the signals; it is safe to call more than once.
func (s *Subscription) Close() { s.cancel() }

type subscriber struct {
	state  chan struct{}
	groups chan struct{}
}

type broadcaster struct {
	mu          sync.Mutex
	subscribers map[*subscriber]struct{}
	// groupsGeneration counts groups changes; it moves before the signal
	// goes out, so a reader woken by the signal sees the new value.
	groupsGeneration atomic.Uint64
}

func newBroadcaster() *broadcaster {
	return &broadcaster{subscribers: make(map[*subscriber]struct{})}
}

func (b *broadcaster) subscribe() (*Subscription, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.subscribers) >= maxSubscribers {
		return nil, ErrTooManySubscribers
	}
	entry := &subscriber{state: make(chan struct{}, 1), groups: make(chan struct{}, 1)}
	b.subscribers[entry] = struct{}{}
	var once sync.Once
	return &Subscription{
		State:  entry.state,
		Groups: entry.groups,
		cancel: func() {
			once.Do(func() {
				b.mu.Lock()
				delete(b.subscribers, entry)
				b.mu.Unlock()
			})
		},
	}, nil
}

func (b *broadcaster) notifyState() { b.notify(func(s *subscriber) chan struct{} { return s.state }) }
func (b *broadcaster) notifyGroups() {
	b.groupsGeneration.Add(1)
	b.notify(func(s *subscriber) chan struct{} { return s.groups })
}

func (b *broadcaster) notify(pick func(*subscriber) chan struct{}) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for entry := range b.subscribers {
		select {
		case pick(entry) <- struct{}{}:
		default:
		}
	}
}
