package portforward

import (
	"errors"
	"sync"
)

// ErrTooManySubscribers bounds the open change subscriptions.
var ErrTooManySubscribers = errors.New("too_many_streams")

const maxSubscribers = 32

// Subscription signals that a forward or its status changed. The channel
// holds at most one pending signal: a burst coalesces into one wake-up and
// the reader fetches the current list (AGENTS.md §5).
type Subscription struct {
	C      <-chan struct{}
	cancel func()
}

// Close stops the signals; it is safe to call more than once.
func (s *Subscription) Close() { s.cancel() }

type broadcaster struct {
	mu          sync.Mutex
	subscribers map[chan struct{}]struct{}
}

func newBroadcaster() *broadcaster {
	return &broadcaster{subscribers: make(map[chan struct{}]struct{})}
}

func (b *broadcaster) subscribe() (*Subscription, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.subscribers) >= maxSubscribers {
		return nil, ErrTooManySubscribers
	}
	channel := make(chan struct{}, 1)
	b.subscribers[channel] = struct{}{}
	var once sync.Once
	return &Subscription{C: channel, cancel: func() {
		once.Do(func() {
			b.mu.Lock()
			delete(b.subscribers, channel)
			b.mu.Unlock()
		})
	}}, nil
}

func (b *broadcaster) notify() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for channel := range b.subscribers {
		select {
		case channel <- struct{}{}:
		default:
		}
	}
}
