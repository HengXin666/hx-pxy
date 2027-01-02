package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The automatic speed sampler (#253): one loop the service owns wakes about
// every sampleTick with jitter, picks one node among the fastest alive ones
// whose stored result is missing or stale, and runs a small multi-destination
// test through the probe. It stays within a daily byte budget counted from
// the stored auto results, skips while paused or on a metered link, waits
// sampleSettle after a user test, and a user test that starts while a sample
// runs cancels it first

var (
	sampleStartDelay     = 5 * time.Minute
	sampleTick           = 20 * time.Minute
	sampleSettle         = 2 * time.Minute
	sampleRefresh        = 24 * time.Hour
	samplePreemptWait    = 5 * time.Second
	sampleCandidates     = 32
	sampleBytesPerDest   = int64(3_000_000)
	sampleTotalBytes     = int64(12_000_000)
	sampleSecondsPerDest = 6
)

// DefaultSpeedSampleDailyMB is the sampler's budget before the owner picks one; MaxSpeedSampleDailyMB caps it
const (
	DefaultSpeedSampleDailyMB = 300
	MaxSpeedSampleDailyMB     = 10_000
)

// Sampler skip reasons
const (
	SampleSkipMetered     = "metered"
	SampleSkipBudget      = "budget"
	SampleSkipUserTest    = "user_test"
	SampleSkipNoCandidate = "no_candidate"
	SampleSkipProbeBusy   = "probe_busy"
)

// SpeedSampleSettings: Auto runs the sampler; Metered skips it on a link the owner pays by the byte; DailyMB
// is the most the sampler downloads in one local day (0 reads as the default)
type SpeedSampleSettings struct {
	Auto    bool `json:"auto"`
	Metered bool `json:"metered"`
	DailyMB int  `json:"dailyMB"`
}

func (c SpeedSampleSettings) dailyBytes() int64 {
	if c.DailyMB <= 0 {
		return DefaultSpeedSampleDailyMB * 1_000_000
	}
	return int64(min(c.DailyMB, MaxSpeedSampleDailyMB)) * 1_000_000
}

// SpeedSampleLast is the sampler's newest finished attempt
type SpeedSampleLast struct {
	Node              string    `json:"node"`
	At                time.Time `json:"at"`
	MedianBytesPerSec float64   `json:"medianBytesPerSec"`
	VideoBand         string    `json:"videoBand"`
	TotalBytes        int64     `json:"totalBytes"`
	Error             string    `json:"error,omitempty"`
}

// SpeedSamplerStatus is GET /speed/sampler. State is off, idle, waiting (Reason says why) or running
type SpeedSamplerStatus struct {
	SpeedSampleSettings
	DailyBudgetBytes int64            `json:"dailyBudgetBytes"`
	UsedTodayBytes   int64            `json:"usedTodayBytes"`
	State            string           `json:"state"`
	Reason           string           `json:"reason,omitempty"`
	Current          string           `json:"current,omitempty"`
	Error            string           `json:"error,omitempty"`
	Last             *SpeedSampleLast `json:"last,omitempty"`
	NextAt           *time.Time       `json:"nextAt,omitempty"`
}

// SpeedSampleUpdate is PUT /speed/sampler; a missing field stays
type SpeedSampleUpdate struct {
	Auto    *bool `json:"auto,omitempty"`
	Metered *bool `json:"metered,omitempty"`
	DailyMB *int  `json:"dailyMB,omitempty"`
}

type speedSampler struct {
	store SpeedStore
	wake  chan struct{}

	mu           sync.Mutex
	cancel       context.CancelFunc
	done         chan struct{}
	state        string
	reason       string
	err          string
	current      string
	last         *SpeedSampleLast
	nextAt       time.Time
	sampleCancel context.CancelFunc
	sampleDone   chan struct{}
	// userTests counts running user tests; lastTest is when the newest ended, in unix nanoseconds
	userTests atomic.Int64
	lastTest  atomic.Int64
}

func newSpeedSampler(records SpeedStore) *speedSampler {
	return &speedSampler{store: records, wake: make(chan struct{}, 1)}
}

// userTest marks a user test and cancels a running sample, waiting for it to let go of the probe
func (r *speedSampler) userTest(now func() time.Time) func() {
	if r == nil {
		return func() {}
	}
	r.userTests.Add(1)
	r.preempt()
	return func() {
		r.lastTest.Store(now().UnixNano())
		r.userTests.Add(-1)
	}
}

func (r *speedSampler) preempt() {
	r.mu.Lock()
	cancel, done := r.sampleCancel, r.sampleDone
	r.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	select {
	case <-done:
	case <-time.After(samplePreemptWait):
	}
}

func (r *speedSampler) set(state, reason string, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state, r.reason, r.err = state, reason, ""
	if err != nil {
		r.err = err.Error()
	}
}

// startSpeedSampler starts the loop once; Shutdown stops it
/*
低频自动测速: 每轮只测一个节点, 有每日字节预算, 用户测试时让路
*/
func (s *Service) startSpeedSampler() {
	runner := s.speed
	if runner == nil || s.dataplane == nil {
		return
	}
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.done != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	runner.cancel, runner.done, runner.state = cancel, make(chan struct{}), "idle"
	go s.speedSampleLoop(ctx, runner.done)
}

func (s *Service) stopSpeedSampler() {
	if s.speed == nil {
		return
	}
	s.speed.mu.Lock()
	cancel, done := s.speed.cancel, s.speed.done
	s.speed.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func (s *Service) speedSampleLoop(ctx context.Context, done chan struct{}) {
	defer close(done)
	runner := s.speed
	timer := time.NewTimer(sampleStartDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		case <-runner.wake:
		}
		wait := s.sampleRound(ctx)
		if ctx.Err() != nil {
			return
		}
		runner.mu.Lock()
		runner.nextAt = s.now().Add(wait)
		runner.mu.Unlock()
		timer.Reset(wait)
	}
}

// jittered spreads a wait by up to a quarter either way
func jittered(wait time.Duration) time.Duration {
	quarter := int64(wait / 4)
	if quarter <= 0 {
		return wait
	}
	return wait - time.Duration(quarter) + time.Duration(rand.Int64N(2*quarter+1))
}

// sampleRound runs at most one sample and returns the wait before the next round
func (s *Service) sampleRound(ctx context.Context) time.Duration {
	runner := s.speed
	settings, err := s.Settings(ctx)
	if err != nil {
		runner.set("idle", "", err)
		return jittered(sampleTick)
	}
	config := settings.SpeedSample
	switch {
	case !config.Auto:
		runner.set("off", "", nil)
		return 24 * time.Hour
	case config.Metered:
		runner.set("waiting", SampleSkipMetered, nil)
		return jittered(sampleTick)
	}
	if wait := s.sampleUnsettled(); wait > 0 {
		runner.set("waiting", SampleSkipUserTest, nil)
		return wait
	}
	now := s.now()
	used, err := runner.store.ClientSpeedBytesSince(ctx, SpeedSourceAuto, startOfDay(now))
	if err != nil {
		runner.set("idle", "", err)
		return jittered(sampleTick)
	}
	if used+sampleTotalBytes > config.dailyBytes() {
		runner.set("waiting", SampleSkipBudget, nil)
		return startOfDay(now).AddDate(0, 0, 1).Sub(now) + jittered(sampleTick)
	}
	node, err := s.sampleCandidate(ctx)
	if err != nil || node == "" {
		runner.set("waiting", SampleSkipNoCandidate, err)
		return jittered(sampleTick)
	}
	return s.runSample(ctx, node)
}

// runSample tests one node unless a user test got there first
func (s *Service) runSample(ctx context.Context, node string) time.Duration {
	runner := s.speed
	sampleContext, cancel := context.WithCancel(ctx)
	defer cancel()
	runner.mu.Lock()
	if runner.userTests.Load() > 0 {
		runner.mu.Unlock()
		runner.set("waiting", SampleSkipUserTest, nil)
		return sampleSettle
	}
	sampleDone := make(chan struct{})
	runner.sampleCancel, runner.sampleDone = cancel, sampleDone
	runner.state, runner.reason, runner.err, runner.current = "running", "", "", node
	runner.mu.Unlock()
	result, err := s.multiSpeed(sampleContext, MultiSpeedRequest{Proxy: node, MaxBytesPerDest: sampleBytesPerDest,
		MaxSecondsPerDest: sampleSecondsPerDest, MaxTotalBytes: sampleTotalBytes}, nil, nil)
	preempted := sampleContext.Err() != nil && ctx.Err() == nil
	runner.mu.Lock()
	runner.sampleCancel, runner.sampleDone, runner.current = nil, nil, ""
	close(sampleDone)
	runner.mu.Unlock()
	if ctx.Err() != nil {
		return 0
	}
	last := &SpeedSampleLast{Node: node, At: s.now().UTC()}
	wait, state, reason := jittered(sampleTick), "idle", ""
	switch {
	case preempted:
		last.Error, wait, state, reason = "preempted", sampleSettle, "waiting", SampleSkipUserTest
	case errors.Is(err, ErrProbeBusy):
		last.Error, wait, state, reason = err.Error(), time.Minute, "waiting", SampleSkipProbeBusy
	case err != nil:
		last.Error = err.Error()
	default:
		s.recordSpeed(ctx, result, SpeedSourceAuto)
		last.Node, last.MedianBytesPerSec, last.VideoBand = result.Node, result.Summary.MedianBytesPerSec, result.Summary.VideoBand
		last.TotalBytes = result.Summary.TotalBytes
	}
	runner.mu.Lock()
	runner.last, runner.state, runner.reason = last, state, reason
	runner.mu.Unlock()
	return wait
}

// sampleUnsettled is how much longer the sampler waits for no user test to have run for sampleSettle
func (s *Service) sampleUnsettled() time.Duration {
	runner := s.speed
	if runner.userTests.Load() > 0 {
		return sampleSettle
	}
	if last := runner.lastTest.Load(); last != 0 {
		if since := time.Duration(s.now().UnixNano() - last); since < sampleSettle {
			return sampleSettle - since
		}
	}
	return 0
}

// sampleCandidate is the node to test next: among the sampleCandidates alive nodes with the lowest delay, one
// never tested first, else the one whose newest result is oldest and older than sampleRefresh
func (s *Service) sampleCandidate(ctx context.Context) (string, error) {
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return "", err
	}
	candidates := aliveByDelay(groups)
	if len(candidates) > sampleCandidates {
		candidates = candidates[:sampleCandidates]
	}
	latest, err := s.NodeSpeeds(ctx)
	if err != nil {
		return "", err
	}
	best, bestAt := "", time.Time{}
	for _, name := range candidates {
		speed, tested := latest[name]
		if !tested {
			return name, nil
		}
		if s.now().Sub(speed.TestedAt) >= sampleRefresh && (best == "" || speed.TestedAt.Before(bestAt)) {
			best, bestAt = name, speed.TestedAt
		}
	}
	return best, nil
}

// aliveByDelay lists each leaf node that answered its last latency test once, fastest first
func aliveByDelay(groups []Group) []string {
	isGroup := map[string]bool{}
	for _, group := range groups {
		isGroup[group.Name] = true
	}
	delays := map[string]int{}
	names := []string{}
	for _, group := range groups {
		for _, member := range group.All {
			name := strings.TrimSpace(member.Name)
			if _, seen := delays[name]; seen || name == "" || isGroup[name] || builtinProxy(name) || HiddenGroup(name) ||
				member.Origin == "egress" || member.Placeholder || !member.Alive || member.Delay <= 0 {
				continue
			}
			delays[name] = member.Delay
			names = append(names, name)
		}
	}
	sort.SliceStable(names, func(a, b int) bool { return delays[names[a]] < delays[names[b]] })
	return names
}

func startOfDay(now time.Time) time.Time {
	year, month, day := now.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, now.Location())
}

// SpeedSampler reports the sampler
func (s *Service) SpeedSampler(ctx context.Context) (SpeedSamplerStatus, error) {
	if s.speed == nil {
		return SpeedSamplerStatus{}, ErrNotFound
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return SpeedSamplerStatus{}, err
	}
	used, err := s.speed.store.ClientSpeedBytesSince(ctx, SpeedSourceAuto, startOfDay(s.now()))
	if err != nil {
		return SpeedSamplerStatus{}, err
	}
	runner := s.speed
	runner.mu.Lock()
	defer runner.mu.Unlock()
	status := SpeedSamplerStatus{SpeedSampleSettings: settings.SpeedSample, DailyBudgetBytes: settings.SpeedSample.dailyBytes(),
		UsedTodayBytes: used, State: runner.state, Reason: runner.reason, Current: runner.current, Error: runner.err, Last: runner.last}
	if status.State == "" {
		status.State = "off"
	}
	if !runner.nextAt.IsZero() && status.Current == "" {
		next := runner.nextAt.UTC()
		status.NextAt = &next
	}
	return status, nil
}

// SetSpeedSampler changes the switch, the metered flag or the budget and wakes the loop; turning it off stops
// a running sample
func (s *Service) SetSpeedSampler(ctx context.Context, update SpeedSampleUpdate) (SpeedSamplerStatus, error) {
	if s.speed == nil {
		return SpeedSamplerStatus{}, ErrNotFound
	}
	if mb := update.DailyMB; mb != nil && (*mb < 1 || *mb > MaxSpeedSampleDailyMB) {
		return SpeedSamplerStatus{}, fmt.Errorf("%w: dailyMB %d is not 1..%d", ErrInvalid, *mb, MaxSpeedSampleDailyMB)
	}
	s.mu.Lock()
	settings, err := s.Settings(ctx)
	if err == nil {
		if update.Auto != nil {
			settings.SpeedSample.Auto = *update.Auto
		}
		if update.Metered != nil {
			settings.SpeedSample.Metered = *update.Metered
		}
		if update.DailyMB != nil {
			settings.SpeedSample.DailyMB = *update.DailyMB
		}
		err = s.saveSettings(ctx, settings)
	}
	s.mu.Unlock()
	if err != nil {
		return SpeedSamplerStatus{}, err
	}
	s.bump()
	if !settings.SpeedSample.Auto || settings.SpeedSample.Metered {
		s.speed.preempt()
	}
	s.RunSpeedSampler()
	return s.SpeedSampler(ctx)
}

// RunSpeedSampler starts a round now instead of at the next tick
func (s *Service) RunSpeedSampler() {
	if s.speed == nil {
		return
	}
	select {
	case s.speed.wake <- struct{}{}:
	default:
	}
}
