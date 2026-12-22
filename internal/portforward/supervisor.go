package portforward

import (
	"context"
	"log/slog"
	"net"
	"os/exec"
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
// goroutine that waits on it.
type Supervisor struct {
	command  string
	logger   *slog.Logger
	onChange func()
	backoff  Backoff
	now      func() time.Time

	mu       sync.Mutex
	ctx      context.Context // nil until Run starts, and again after it stops
	desired  map[string]spec
	runners  map[string]*runner
	statuses map[string]Status
	wg       sync.WaitGroup
}

type runner struct {
	spec   spec
	cancel context.CancelFunc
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

// Run starts the desired forwards and keeps them running until ctx ends,
// then stops every ssh process and returns once all runners exited.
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
	if r := s.runners[id]; r != nil {
		r.cancel()
		delete(s.runners, id)
	}
	status := s.statuses[id]
	status.Restarts++
	s.statuses[id] = status
	if s.ctx != nil {
		s.startLocked(id, desired)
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
	for id, r := range s.runners {
		if desired, ok := s.desired[id]; !ok || desired != r.spec {
			r.cancel()
			delete(s.runners, id)
		}
	}
	for id, desired := range s.desired {
		if s.runners[id] == nil {
			s.startLocked(id, desired)
		}
	}
}

func (s *Supervisor) startLocked(id string, desired spec) {
	ctx, cancel := context.WithCancel(s.ctx)
	r := &runner{spec: desired, cancel: cancel}
	s.runners[id] = r
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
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

// runOnce runs one ssh process until it exits or ctx ends, and returns the
// last line ssh wrote to stderr.
func (s *Supervisor) runOnce(ctx context.Context, id string, r *runner) string {
	cmd := exec.Command(s.command, r.spec.sshArguments()...)
	stderr := &tailBuffer{limit: stderrTail}
	cmd.Stderr = stderr
	configureProcess(cmd)
	if err := cmd.Start(); err != nil {
		return "start ssh: " + err.Error()
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	defer func() {
		select {
		case <-exited:
		default:
			_ = cmd.Process.Kill()
			<-exited
		}
	}()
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
		case <-exited:
			return exitLine(stderr, cmd)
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

func exitLine(stderr *tailBuffer, cmd *exec.Cmd) string {
	if line := stderr.lastLine(); line != "" {
		return line
	}
	if cmd.ProcessState != nil {
		return "ssh exited: " + cmd.ProcessState.String()
	}
	return "ssh exited"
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
