package portforward

import (
	"context"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Backoff bounds the restarts of one forward: the delay doubles from Min to
// Max after each exit and drops back to Min once ssh stayed up for Stable.
type Backoff struct {
	Min, Max, Stable time.Duration
}

// DefaultBackoff is the production restart policy.
var DefaultBackoff = Backoff{Min: time.Second, Max: time.Minute, Stable: 30 * time.Second}

const (
	startPoll   = 200 * time.Millisecond
	healthEvery = 10 * time.Second
	dialTimeout = time.Second
	stderrTail  = 4096
)

// Supervisor runs one ssh process per enabled forward. Run owns it: every
// runner goroutine is started under its lock with the Run context and is
// waited for before Run returns. Each runner owns its process and the one
// goroutine that watches it; a runner replacing another for the same
// forward starts only after the old one stopped its ssh.
//
// With a state directory (persistIn) ssh outlives the daemon: Run's end
// leaves every ssh running and recorded, and the next Supervisor adopts it.
type Supervisor struct {
	command  string
	logger   *slog.Logger
	onChange func()
	backoff  Backoff
	now      func() time.Time
	records  records
	// stopMarker, when the file exists at shutdown, stops ssh instead.
	stopMarker string

	mu       sync.Mutex
	ctx      context.Context // nil until Run starts, and again after it stops
	desired  map[string]spec
	runners  map[string]*runner
	statuses map[string]Status
	wg       sync.WaitGroup
	// synced: Sync ran, so desired is the stored set; swept: the records
	// of forwards outside it were stopped once.
	synced, swept bool
}

type runner struct {
	spec   spec
	cancel context.CancelFunc
	// parent is the Run context: its end means shutdown, not a stop.
	parent context.Context
	// done closes when the runner and its ssh are gone.
	done chan struct{}
}

// NewSupervisor runs `command` (the ssh client). onChange is called, without
// any lock held, whenever a status changes.
func NewSupervisor(command string, backoff Backoff, logger *slog.Logger, onChange func()) *Supervisor {
	if logger == nil {
		logger = slog.Default()
	}
	if onChange == nil {
		onChange = func() {}
	}
	return &Supervisor{
		command: command, logger: logger, onChange: onChange, backoff: backoff, now: time.Now,
		desired: make(map[string]spec), runners: make(map[string]*runner), statuses: make(map[string]Status),
	}
}

// persistIn records each ssh in dir and leaves it running when Run ends
// (Linux only); markerPath, when it exists at that moment, stops them
// instead. Call it before Run.
func (s *Supervisor) persistIn(dir, markerPath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records, s.stopMarker = records{dir: dir}, markerPath
}

// Run starts the desired forwards (adopting the ssh a previous daemon left)
// and keeps them running until ctx ends, then stops every ssh process, or
// leaves it running when persisting, and returns once all runners exited.
func (s *Supervisor) Run(ctx context.Context) error {
	s.mu.Lock()
	s.ctx = ctx
	s.reconcileLocked()
	s.mu.Unlock()
	<-ctx.Done()
	s.mu.Lock()
	s.ctx = nil
	for id, r := range s.runners {
		r.cancel()
		delete(s.runners, id)
	}
	s.mu.Unlock()
	s.wg.Wait()
	return nil
}

// Sync replaces the desired set with the enabled forwards: new ones start,
// removed or disabled ones stop, and a changed command line restarts.
func (s *Supervisor) Sync(forwards []Forward) {
	s.mu.Lock()
	s.synced = true
	s.desired = make(map[string]spec, len(forwards))
	for _, forward := range forwards {
		if forward.Enabled {
			s.desired[forward.ID] = forward.spec()
		}
	}
	for id := range s.statuses {
		if _, ok := s.desired[id]; !ok {
			delete(s.statuses, id)
		}
	}
	s.reconcileLocked()
	s.mu.Unlock()
	s.onChange()
}

// Restart stops and starts one forward's ssh at once, skipping any backoff.
func (s *Supervisor) Restart(id string) bool {
	s.mu.Lock()
	desired, ok := s.desired[id]
	if !ok {
		s.mu.Unlock()
		return false
	}
	var previous <-chan struct{}
	if r := s.runners[id]; r != nil {
		r.cancel()
		delete(s.runners, id)
		previous = r.done
	}
	status := s.statuses[id]
	status.Restarts++
	s.statuses[id] = status
	if s.ctx != nil {
		s.startLocked(id, desired, previous)
	}
	s.mu.Unlock()
	s.onChange()
	return true
}

// Status returns one forward's status; ok is false when it is not desired.
func (s *Supervisor) Status(id string) (Status, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, desired := s.desired[id]; !desired {
		return Status{}, false
	}
	status, ok := s.statuses[id]
	if !ok {
		status = Status{State: StateStarting}
	}
	return status, true
}

func (s *Supervisor) reconcileLocked() {
	if s.ctx == nil {
		return
	}
	if s.synced && !s.swept && s.records.enabled() {
		s.swept = true
		s.sweepLocked()
	}
	previous := make(map[string]<-chan struct{})
	for id, r := range s.runners {
		if desired, ok := s.desired[id]; !ok || desired != r.spec {
			r.cancel()
			delete(s.runners, id)
			previous[id] = r.done
		}
	}
	for id, desired := range s.desired {
		if s.runners[id] == nil {
			s.startLocked(id, desired, previous[id])
		}
	}
}

// startLocked starts a runner; after, when set, is the done of the runner
// it replaces, so two ssh never race for the same port or record.
func (s *Supervisor) startLocked(id string, desired spec, after <-chan struct{}) {
	ctx, cancel := context.WithCancel(s.ctx)
	r := &runner{spec: desired, cancel: cancel, parent: s.ctx, done: make(chan struct{})}
	s.runners[id] = r
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer close(r.done)
		defer cancel()
		if after != nil {
			select {
			case <-after:
			case <-ctx.Done():
				return
			}
		}
		s.loop(ctx, id, r)
	}()
}

// update changes the status of id if r is still its runner.
func (s *Supervisor) update(id string, r *runner, change func(*Status)) {
	s.mu.Lock()
	if s.runners[id] != r {
		s.mu.Unlock()
		return
	}
	before := s.statuses[id]
	after := before
	change(&after)
	s.statuses[id] = after
	s.mu.Unlock()
	if !sameStatus(before, after) {
		s.onChange()
	}
}

func sameStatus(a, b Status) bool {
	sameRetry := (a.NextRetryAt == nil) == (b.NextRetryAt == nil) &&
		(a.NextRetryAt == nil || a.NextRetryAt.Equal(*b.NextRetryAt))
	return a.State == b.State && a.Healthy == b.Healthy && a.LastError == b.LastError &&
		a.Since.Equal(b.Since) && a.Restarts == b.Restarts && sameRetry
}

// loop runs ssh, and after each exit waits out the backoff and runs it again.
func (s *Supervisor) loop(ctx context.Context, id string, r *runner) {
	delay := s.backoff.Min
	for {
		started := s.now()
		lastError := s.runOnce(ctx, id, r)
		if ctx.Err() != nil {
			return
		}
		if s.now().Sub(started) >= s.backoff.Stable {
			delay = s.backoff.Min
		}
		next := s.now().Add(delay)
		s.logger.Warn("port forward ssh exited", "component", "portforward", "forward_id", id,
			"error", lastError, "retry_in", delay.String())
		s.update(id, r, func(status *Status) {
			*status = Status{State: StateFailed, LastError: lastError, Since: s.now(),
				Restarts: status.Restarts + 1, NextRetryAt: &next}
		})
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		delay = min(delay*2, s.backoff.Max)
	}
}

// runOnce adopts the recorded ssh or starts one, watches it until it exits
// or ctx ends, and returns the last line ssh wrote to stderr.
func (s *Supervisor) runOnce(ctx context.Context, id string, r *runner) string {
	process := s.adoptRecorded(id, r.spec)
	if process == nil {
		started, err := s.spawn(id, r.spec)
		if err != nil {
			return "start ssh: " + err.Error()
		}
		process = started
	}
	defer s.finish(id, r, process)
	s.update(id, r, func(status *Status) {
		*status = Status{State: StateStarting, Since: s.now(), Restarts: status.Restarts, LastError: status.LastError}
	})
	address := net.JoinHostPort(r.spec.LocalHost, strconv.Itoa(r.spec.LocalPort))
	ticker := time.NewTicker(startPoll)
	defer ticker.Stop()
	running := false
	for {
		select {
		case <-ctx.Done():
			return ""
		case <-process.done:
			return process.exitLine()
		case <-ticker.C:
			healthy := dialable(address)
			if !running && healthy {
				running = true
				ticker.Reset(healthEvery)
				s.logger.Info("port forward running", "component", "portforward", "forward_id", id, "local", address)
				s.update(id, r, func(status *Status) {
					*status = Status{State: StateRunning, Healthy: true, Since: s.now(), Restarts: status.Restarts}
				})
				continue
			}
			if running {
				s.update(id, r, func(status *Status) { status.Healthy = healthy })
			}
		}
	}
}

func dialable(address string) bool {
	connection, err := net.DialTimeout("tcp", address, dialTimeout)
	if err != nil {
		return false
	}
	_ = connection.Close()
	return true
}

// tailBuffer keeps the last limit bytes ssh wrote to stderr.
type tailBuffer struct {
	mu    sync.Mutex
	limit int
	data  []byte
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.limit {
		b.data = append([]byte(nil), b.data[len(b.data)-b.limit:]...)
	}
	return len(p), nil
}

// lastLine is the last non-empty line, cut to 300 characters.
func (b *tailBuffer) lastLine() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	lines := strings.Split(strings.TrimSpace(string(b.data)), "\n")
	line := strings.TrimSpace(lines[len(lines)-1])
	if runes := []rune(line); len(runes) > 300 {
		line = string(runes[:300])
	}
	return line
}
