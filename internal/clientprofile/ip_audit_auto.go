package clientprofile

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// The automatic IP audit (docs/IP_QUALITY.md): a loop the service owns
// wakes every autoTick, runs a pass over the nodes that are due, and
// rebuilds the class groups when their members changed. It waits while the
// user tests latency or speed, or runs a manual audit, so it never skews a
// measurement. It is gentle on an upgrade: the first pass waits until the
// client has been up autoStartDelay, every pass starts only after
// autoSettle without a user test, and traces are capped per minute

var (
	autoStartDelay = 2 * time.Minute
	// autoSettle is how long no latency/speed test or manual audit must
	// have run before a pass starts
	autoSettle = 2 * time.Minute
	autoTick   = 10 * time.Minute
	// autoQuiet is how long after a latency or speed test the audit waits
	autoQuiet = 15 * time.Second
	// autoRebuildEvery bounds group rebuilds while a pass is still running
	autoRebuildEvery = 5 * time.Minute
)

// Pause reasons
const (
	PausedLatencyTest = "latency_test"
	PausedManualRun   = "manual_run"
)

// IPAutoStatus is GET /ip-audit/auto. State is off, idle, running or paused
type IPAutoStatus struct {
	Auto       bool        `json:"auto"`
	EveryHours int         `json:"everyHours"`
	Slots      int         `json:"slots"`
	State      string      `json:"state"`
	PausedFor  string      `json:"pausedFor,omitempty"`
	Error      string      `json:"error,omitempty"`
	Current    *IPAutoPass `json:"current,omitempty"`
	Last       *IPAutoPass `json:"last,omitempty"`
	NextAt     *time.Time  `json:"nextAt,omitempty"`
}

// IPAutoUpdate is PUT /ip-audit/auto; a missing field stays
type IPAutoUpdate struct {
	Auto       *bool `json:"auto,omitempty"`
	EveryHours *int  `json:"everyHours,omitempty"`
}

type autoLoop struct {
	cancel    context.CancelFunc
	done      chan struct{}
	wake      chan struct{}
	state     string
	pausedFor string
	err       string
	current   *autoPass
	stopPass  context.CancelFunc
	last      *IPAutoPass
	nextAt    time.Time
	// userTests counts running latency and speed tests; lastTest is when
	// the newest one ended, in unix nanoseconds
	userTests atomic.Int64
	lastTest  atomic.Int64
}

// startAutoAudit starts the loop once; Shutdown stops it
/*
自动 IP 质量分类: 按出口去重的后台验货, 五个分类组, 标签变了才重建
.agents/notes/implemented/feature/2026-12-30-ip-auto-class.md
*/
func (s *Service) startAutoAudit() {
	runner := s.ipAudit
	if runner == nil || s.dataplane == nil {
		return
	}
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.auto.done != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	runner.auto.cancel, runner.auto.done, runner.auto.state = cancel, make(chan struct{}), "idle"
	go s.autoAuditLoop(ctx, runner.auto.done)
}

func (s *Service) stopAutoAudit() {
	runner := s.ipAudit
	runner.mu.Lock()
	cancel, done := runner.auto.cancel, runner.auto.done
	runner.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (s *Service) autoAuditLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
	runner := s.ipAudit
	timer := time.NewTimer(autoStartDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-runner.auto.wake:
		}
		wait := s.autoRound(ctx)
		if ctx.Err() != nil {
			return
		}
		runner.mu.Lock()
		runner.auto.nextAt = s.now().Add(wait)
		runner.mu.Unlock()
		timer.Reset(wait)
	}
}

// autoRound runs one pass when the audit is on and returns the wait
// before the next one
func (s *Service) autoRound(ctx context.Context) time.Duration {
	runner := s.ipAudit
	settings, err := s.Settings(ctx)
	if err != nil {
		runner.setAutoState("idle", err)
		return autoTick
	}
	if !settings.IPAudit.Auto {
		runner.setAutoState("off", s.releaseAuditSlots(ctx))
		return 24 * time.Hour
	}
	if wait := s.autoUnsettled(); wait > 0 {
		runner.setAutoState("idle", nil)
		return wait
	}
	ports, err := s.ensureAuditSlots(ctx)
	if err != nil {
		runner.setAutoState("idle", err)
		return autoTick
	}
	leaves, err := s.auditLeaves(ctx)
	if err != nil {
		runner.setAutoState("idle", err)
		return autoTick
	}
	keys, err := s.ipAuditKeys(ctx)
	if err != nil {
		runner.setAutoState("idle", err)
		return autoTick
	}
	stored, err := s.storedSummaries(ctx)
	if err != nil {
		runner.setAutoState("idle", err)
		return autoTick
	}
	every := time.Duration(settings.IPAudit.EveryHours) * time.Hour
	pass := newAutoPass(runner.dueNodes(leaves, every, s.now()), stored, every, s.now().UTC())
	passCtx, stopPass := context.WithCancel(ctx)
	defer stopPass()
	runner.mu.Lock()
	runner.auto.current, runner.auto.stopPass, runner.auto.state, runner.auto.err = pass, stopPass, "running", ""
	runner.mu.Unlock()
	rebuilding := s.rebuildWhileRunning(passCtx)
	s.runAutoPass(passCtx, ports, pass, keys)
	rebuilding()
	if ctx.Err() != nil {
		return 0
	}
	s.rebuildClassGroups(ctx)
	pass.mu.Lock()
	stats := pass.stats
	pass.mu.Unlock()
	runner.mu.Lock()
	runner.auto.current, runner.auto.stopPass, runner.auto.last, runner.auto.state = nil, nil, &stats, "idle"
	runner.mu.Unlock()
	if passCtx.Err() != nil {
		return time.Second
	}
	return autoTick
}

// rebuildWhileRunning rebuilds the groups every autoRebuildEvery during a
// long pass, so the first results show up early; the returned func stops it
func (s *Service) rebuildWhileRunning(ctx context.Context) func() {
	ctx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		ticker := time.NewTicker(autoRebuildEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if s.waitIdle(ctx) == nil {
					s.rebuildClassGroups(ctx)
				}
			}
		}
	}()
	return func() { cancel(); <-stopped }
}

func (r *ipAuditRunner) setAutoState(state string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.auto.state, r.auto.err = state, ""
	if err != nil {
		r.auto.err = err.Error()
	}
}

// auditLeaves are every proxy the running document has, by GLOBAL
func (s *Service) auditLeaves(ctx context.Context) ([]string, error) {
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return nil, err
	}
	isGroup := map[string]bool{}
	for _, group := range groups {
		isGroup[group.Name] = true
	}
	seen := map[string]bool{}
	leaves := []string{}
	for _, group := range groups {
		for _, member := range group.All {
			name := strings.TrimSpace(member.Name)
			if name == "" || seen[name] || isGroup[name] || builtinProxy(name) || HiddenGroup(name) || member.Origin == "egress" || member.Placeholder {
				continue
			}
			seen[name] = true
			leaves = append(leaves, name)
		}
	}
	return leaves, nil
}

func (s *Service) storedSummaries(ctx context.Context) (map[string]store.ClientIPAuditRecord, error) {
	records, err := s.ipAudit.store.ListClientIPAudits(ctx)
	if err != nil {
		return nil, err
	}
	stored := make(map[string]store.ClientIPAuditRecord, len(records))
	for _, record := range records {
		stored[record.Node] = record
	}
	return stored, nil
}

// waitIdle blocks while a latency or speed test or a manual audit runs, and
// for autoQuiet after a test
func (s *Service) waitIdle(ctx context.Context) error {
	runner := s.ipAudit
	paused := false
	defer func() {
		if paused {
			runner.mu.Lock()
			if runner.auto.state == "paused" {
				runner.auto.state, runner.auto.pausedFor = "running", ""
			}
			runner.mu.Unlock()
		}
	}()
	for {
		reason := s.autoPauseReason()
		if reason == "" {
			return ctx.Err()
		}
		runner.mu.Lock()
		if runner.auto.state == "running" || runner.auto.state == "paused" {
			runner.auto.state, runner.auto.pausedFor, paused = "paused", reason, true
		}
		runner.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (s *Service) autoPauseReason() string {
	runner := s.ipAudit
	if runner.auto.userTests.Load() > 0 || s.now().UnixNano()-runner.auto.lastTest.Load() < int64(autoQuiet) {
		return PausedLatencyTest
	}
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.run != nil && runner.run.State == "running" {
		return PausedManualRun
	}
	return ""
}

// autoUnsettled is how much longer a pass must wait for the user to have
// been idle autoSettle: no latency or speed test and no manual audit
func (s *Service) autoUnsettled() time.Duration {
	runner := s.ipAudit
	if runner.auto.userTests.Load() > 0 {
		return autoSettle
	}
	runner.mu.Lock()
	manual := runner.run != nil && runner.run.State == "running"
	runner.mu.Unlock()
	if manual {
		return autoSettle
	}
	if last := runner.auto.lastTest.Load(); last != 0 {
		if since := time.Duration(s.now().UnixNano() - last); since < autoSettle {
			return autoSettle - since
		}
	}
	return 0
}

// userTest marks a latency or speed test for its duration and stops a
// running speed sample first; defer the returned func
func (s *Service) userTest() func() {
	endSample := s.speed.userTest(s.now)
	if s.ipAudit == nil {
		return endSample
	}
	auto := &s.ipAudit.auto
	auto.userTests.Add(1)
	return func() {
		auto.lastTest.Store(s.now().UnixNano())
		auto.userTests.Add(-1)
		endSample()
	}
}

// IPAutoAudit reports the automatic audit
func (s *Service) IPAutoAudit(ctx context.Context) (IPAutoStatus, error) {
	if s.ipAudit == nil {
		return IPAutoStatus{}, ErrNotFound
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return IPAutoStatus{}, err
	}
	runner := s.ipAudit
	runner.mu.Lock()
	defer runner.mu.Unlock()
	status := IPAutoStatus{Auto: settings.IPAudit.Auto, EveryHours: settings.IPAudit.EveryHours, Slots: IPAuditSlots,
		State: runner.auto.state, PausedFor: runner.auto.pausedFor, Error: runner.auto.err, Last: runner.auto.last}
	if status.State == "" {
		status.State = "off"
	}
	if current := runner.auto.current; current != nil {
		current.mu.Lock()
		stats := current.stats
		current.mu.Unlock()
		status.Current = &stats
	}
	if !runner.auto.nextAt.IsZero() && status.Current == nil {
		next := runner.auto.nextAt.UTC()
		status.NextAt = &next
	}
	return status, nil
}

// SetIPAutoAudit changes the switch or the cadence and wakes the loop; it
// touches no listener or group, so nothing is applied here
func (s *Service) SetIPAutoAudit(ctx context.Context, update IPAutoUpdate) (IPAutoStatus, error) {
	if s.ipAudit == nil {
		return IPAutoStatus{}, ErrNotFound
	}
	if hours := update.EveryHours; hours != nil && (*hours < 1 || *hours > 168) {
		return IPAutoStatus{}, fmt.Errorf("%w: everyHours %d is not 1..168", ErrInvalid, *hours)
	}
	s.mu.Lock()
	settings, err := s.Settings(ctx)
	if err == nil {
		if update.Auto != nil {
			settings.IPAudit.Auto = *update.Auto
		}
		if update.EveryHours != nil {
			settings.IPAudit.EveryHours = *update.EveryHours
		}
		err = s.saveSettings(ctx, settings)
	}
	s.mu.Unlock()
	if err != nil {
		return IPAutoStatus{}, err
	}
	s.bump()
	if update.Auto != nil && !*update.Auto {
		s.ipAudit.mu.Lock()
		if stop := s.ipAudit.auto.stopPass; stop != nil {
			stop()
		}
		s.ipAudit.mu.Unlock()
	}
	s.RunIPAutoAudit()
	return s.IPAutoAudit(ctx)
}

// RunIPAutoAudit starts a pass now instead of at the next tick
func (s *Service) RunIPAutoAudit() {
	if s.ipAudit == nil {
		return
	}
	select {
	case s.ipAudit.auto.wake <- struct{}{}:
	default:
	}
}
