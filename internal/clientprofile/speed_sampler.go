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

	"github.com/HengXin666/hx-pxy/internal/store"
)

// The automatic speed sampler (#253), off until the owner turns it on: one
// loop the service owns wakes about every sampleTick with jitter, picks one
// node among the fastest alive ones not sampled for sampleNodeEvery and
// whose stored result is missing or stale, and downloads from one CDN
// destination (rotating, never video) for at most sampleMaxBytes and
// sampleSeconds. It keeps to a monthly byte budget counted from the spend
// ledger (cancelled samples included), skips while paused or on a metered
// link, waits sampleSettle after a user test, and a user test that starts
// while a sample runs cancels it first

var (
	sampleStartDelay  = 5 * time.Minute
	sampleTick        = 20 * time.Minute
	sampleSettle      = 2 * time.Minute
	sampleRefresh     = 24 * time.Hour
	sampleNodeEvery   = 6 * time.Hour
	samplePreemptWait = 5 * time.Second
	sampleCandidates  = 32
	sampleMaxBytes    = int64(2_000_000)
	sampleSeconds     = 5
)

// sampleDestinations are the destinations the sampler rotates through, one per sample; no video
var sampleDestinations = []string{"cloudflare", "apple"}

// Budget: MonthlyMB when the owner set one, else SampleQuotaPercent of the active subscription's monthly quota
// (subscription-userinfo total) when known, else DefaultSpeedSampleMonthlyMB
const (
	DefaultSpeedSampleMonthlyMB = 500
	MaxSpeedSampleMonthlyMB     = 100_000
	SampleQuotaPercent          = 1
	legacySpeedSampleDailyMB    = 300
)

// Budget sources
const (
	SampleBudgetSetting      = "setting"
	SampleBudgetSubscription = "subscription"
	SampleBudgetDefault      = "default"
)

// Sampler skip reasons
const (
	SampleSkipMetered     = "metered"
	SampleSkipBudget      = "budget"
	SampleSkipUserTest    = "user_test"
	SampleSkipNoCandidate = "no_candidate"
	SampleSkipProbeBusy   = "probe_busy"
)

// SpeedSampleSettings: Auto runs the sampler (off by default); Metered skips it on a link the owner pays by the
// byte; MonthlyMB is the most the sampler downloads in one local month, 0 = from the subscription quota.
// Chosen marks a document the owner changed through PUT /speed/sampler; DailyMB is the retired daily budget,
// read only to migrate an older document
type SpeedSampleSettings struct {
	Auto      bool `json:"auto"`
	Metered   bool `json:"metered"`
	MonthlyMB int  `json:"monthlyMB"`
	Chosen    bool `json:"chosen,omitempty"`
	DailyMB   int  `json:"dailyMB,omitempty"`
}

// migrated turns an older document off unless the owner changed it: one that never set a budget or still holds
// the old default 300 MB/day was the old default, not a choice
func (c SpeedSampleSettings) migrated() SpeedSampleSettings {
	if !c.Chosen {
		if c.DailyMB == 0 || c.DailyMB == legacySpeedSampleDailyMB {
			c.Auto = false
		} else {
			c.Chosen = true
		}
	}
	c.DailyMB = 0
	return c
}

// SampleBudget is the sampler's budget this month and what it is counted against
type SampleBudget struct {
	Bytes int64 `json:"bytes"`
	// Source is setting, subscription or default; Subscription is the pool it counts (the active
	// subscription) unless Source is setting, which counts every sample
	Source       string `json:"source"`
	Subscription string `json:"subscription,omitempty"`
	QuotaBytes   int64  `json:"quotaBytes,omitempty"`
}

// sampleBudget is the monthly budget for a given setting and the active subscription's quota (0 = unknown)
func sampleBudget(config SpeedSampleSettings, subscription string, quota int64) SampleBudget {
	if config.MonthlyMB > 0 {
		return SampleBudget{Bytes: int64(min(config.MonthlyMB, MaxSpeedSampleMonthlyMB)) * 1_000_000, Source: SampleBudgetSetting}
	}
	if quota > 0 {
		return SampleBudget{Bytes: quota * SampleQuotaPercent / 100, Source: SampleBudgetSubscription,
			Subscription: subscription, QuotaBytes: quota}
	}
	return SampleBudget{Bytes: DefaultSpeedSampleMonthlyMB * 1_000_000, Source: SampleBudgetDefault, Subscription: subscription}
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

// SpeedTraffic is what speed tests downloaded (both sources, cancelled tests included) in the local day and month
type SpeedTraffic struct {
	TodayBytes       int64                      `json:"todayBytes"`
	MonthBytes       int64                      `json:"monthBytes"`
	AutoTodayBytes   int64                      `json:"autoTodayBytes"`
	AutoMonthBytes   int64                      `json:"autoMonthBytes"`
	ManualTodayBytes int64                      `json:"manualTodayBytes"`
	ManualMonthBytes int64                      `json:"manualMonthBytes"`
	BySubscription   []SubscriptionSpeedTraffic `json:"bySubscription"`
}

// SubscriptionSpeedTraffic is one subscription's test traffic this month; ID is empty for tests no subscription
// was active for
type SubscriptionSpeedTraffic struct {
	ID         string `json:"id"`
	Name       string `json:"name,omitempty"`
	MonthBytes int64  `json:"monthBytes"`
	QuotaBytes int64  `json:"quotaBytes,omitempty"`
}

// SpeedSamplerStatus is GET /speed/sampler. State is off, idle, waiting (Reason says why) or running.
// UsedMonthBytes is what the sampler spent this month against Budget; UsedTodayBytes what it spent today
type SpeedSamplerStatus struct {
	SpeedSampleSettings
	Budget         SampleBudget     `json:"budget"`
	UsedMonthBytes int64            `json:"usedMonthBytes"`
	UsedTodayBytes int64            `json:"usedTodayBytes"`
	Traffic        SpeedTraffic     `json:"traffic"`
	State          string           `json:"state"`
	Reason         string           `json:"reason,omitempty"`
	Current        string           `json:"current,omitempty"`
	Error          string           `json:"error,omitempty"`
	Last           *SpeedSampleLast `json:"last,omitempty"`
	NextAt         *time.Time       `json:"nextAt,omitempty"`
}

// SpeedSampleUpdate is PUT /speed/sampler; a missing field stays; monthlyMB 0 goes back to the quota-based budget
type SpeedSampleUpdate struct {
	Auto      *bool `json:"auto,omitempty"`
	Metered   *bool `json:"metered,omitempty"`
	MonthlyMB *int  `json:"monthlyMB,omitempty"`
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
	// rotation picks the next of sampleDestinations
	rotation int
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
低频自动测速 (默认关): 每轮只测一个节点一个目的地, 按月字节预算 (订阅额度的 1%), 用户测试时让路
.agents/notes/implemented/feature/2027-01-02-speed-frugal.md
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
	budget, used, err := s.sampleSpent(ctx, config, settings.ActiveProfile)
	if err != nil {
		runner.set("idle", "", err)
		return jittered(sampleTick)
	}
	if used+sampleMaxBytes > budget.Bytes {
		runner.set("waiting", SampleSkipBudget, nil)
		return min(startOfMonth(now).AddDate(0, 1, 0).Sub(now), 24*time.Hour) + jittered(sampleTick)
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
	destination := sampleDestinations[runner.rotation%len(sampleDestinations)]
	runner.rotation++
	runner.mu.Unlock()
	var spent atomic.Int64
	result, err := s.multiSpeed(sampleContext, MultiSpeedRequest{Proxy: node, Mode: SpeedModeLight,
		Destinations: []string{destination}, MaxBytesPerDest: sampleMaxBytes, MaxSecondsPerDest: sampleSeconds,
		MaxTotalBytes: sampleMaxBytes, spent: &spent, sample: true}, nil, nil)
	s.recordSpend(ctx, SpeedSourceAuto, firstNonEmpty(result.Node, node), spent.Load())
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
	}
	last.TotalBytes = spent.Load()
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

// sampleCandidate is the node to test next: among the sampleCandidates alive nodes with the lowest delay that
// the sampler spent nothing on for sampleNodeEvery, one never tested first, else the one whose newest result is
// oldest and older than sampleRefresh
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
	recent, err := s.speed.store.ClientSpeedSpendNodes(ctx, SpeedSourceAuto, s.now().Add(-sampleNodeEvery))
	if err != nil {
		return "", err
	}
	best, bestAt := "", time.Time{}
	for _, name := range candidates {
		if recent[name] {
			continue
		}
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

func startOfMonth(now time.Time) time.Time {
	year, month, _ := now.Date()
	return time.Date(year, month, 1, 0, 0, 0, 0, now.Location())
}

// subscriptionQuota is a profile's subscription-userinfo total, 0 when unknown
func (s *Service) subscriptionQuota(ctx context.Context, id string) int64 {
	if id == "" {
		return 0
	}
	profile, err := s.profile(ctx, id)
	if err != nil || profile.Usage == nil || profile.Usage.Total <= 0 {
		return 0
	}
	return profile.Usage.Total
}

// sampleSpent is this month's budget and what the sampler spent against it
func (s *Service) sampleSpent(ctx context.Context, config SpeedSampleSettings, active string) (SampleBudget, int64, error) {
	budget := sampleBudget(config, active, s.subscriptionQuota(ctx, active))
	filter := store.ClientSpeedSpendFilter{Since: startOfMonth(s.now()), Source: SpeedSourceAuto}
	if budget.Source != SampleBudgetSetting {
		filter.BySubscription, filter.Subscription = true, budget.Subscription
	}
	used, err := s.speed.store.ClientSpeedSpent(ctx, filter)
	return budget, used, err
}

// speedTraffic sums the test traffic of the local day and month
func (s *Service) speedTraffic(ctx context.Context) (SpeedTraffic, error) {
	now := s.now()
	traffic := SpeedTraffic{BySubscription: []SubscriptionSpeedTraffic{}}
	sums := []struct {
		into   *int64
		source string
		since  time.Time
	}{
		{&traffic.TodayBytes, "", startOfDay(now)}, {&traffic.MonthBytes, "", startOfMonth(now)},
		{&traffic.AutoTodayBytes, SpeedSourceAuto, startOfDay(now)}, {&traffic.AutoMonthBytes, SpeedSourceAuto, startOfMonth(now)},
		{&traffic.ManualTodayBytes, SpeedSourceManual, startOfDay(now)}, {&traffic.ManualMonthBytes, SpeedSourceManual, startOfMonth(now)},
	}
	for _, sum := range sums {
		value, err := s.speed.store.ClientSpeedSpent(ctx, store.ClientSpeedSpendFilter{Since: sum.since, Source: sum.source})
		if err != nil {
			return SpeedTraffic{}, err
		}
		*sum.into = value
	}
	bySubscription, err := s.speed.store.ClientSpeedSpentBySubscription(ctx, startOfMonth(now))
	if err != nil {
		return SpeedTraffic{}, err
	}
	for id, bytes := range bySubscription {
		entry := SubscriptionSpeedTraffic{ID: id, MonthBytes: bytes}
		if id != "" {
			if profile, err := s.profile(ctx, id); err == nil {
				entry.Name = profile.Name
				if profile.Usage != nil && profile.Usage.Total > 0 {
					entry.QuotaBytes = profile.Usage.Total
				}
			}
		}
		traffic.BySubscription = append(traffic.BySubscription, entry)
	}
	sort.Slice(traffic.BySubscription, func(a, b int) bool { return traffic.BySubscription[a].ID < traffic.BySubscription[b].ID })
	return traffic, nil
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
	budget, used, err := s.sampleSpent(ctx, settings.SpeedSample, settings.ActiveProfile)
	if err != nil {
		return SpeedSamplerStatus{}, err
	}
	traffic, err := s.speedTraffic(ctx)
	if err != nil {
		return SpeedSamplerStatus{}, err
	}
	runner := s.speed
	runner.mu.Lock()
	defer runner.mu.Unlock()
	status := SpeedSamplerStatus{SpeedSampleSettings: settings.SpeedSample, Budget: budget, UsedMonthBytes: used,
		UsedTodayBytes: traffic.AutoTodayBytes, Traffic: traffic, State: runner.state, Reason: runner.reason,
		Current: runner.current, Error: runner.err, Last: runner.last}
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
	if mb := update.MonthlyMB; mb != nil && (*mb < 0 || *mb > MaxSpeedSampleMonthlyMB) {
		return SpeedSamplerStatus{}, fmt.Errorf("%w: monthlyMB %d is not 0..%d", ErrInvalid, *mb, MaxSpeedSampleMonthlyMB)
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
		if update.MonthlyMB != nil {
			settings.SpeedSample.MonthlyMB = *update.MonthlyMB
		}
		settings.SpeedSample.Chosen = true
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
