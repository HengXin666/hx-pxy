package clientprofile

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Multi-destination speed test (多目的地网速, #253): download from several
// public targets (speed_dest.go) through one node and summarise, so a node
// that is fast to Cloudflare but slow to video CDNs shows it. Cost is
// bounded per destination (bytes and seconds) and per test (total bytes);
// destinations run one after another through the probe listener, which
// this shares with real latency and the single speed test.

// Test modes: light (the default) reads at most LightMultiTotalBytes from the CDN destinations and stops a
// destination once its rate holds; full adds the video destinations with the larger full limits and runs only
// when asked for
const (
	SpeedModeLight = "light"
	SpeedModeFull  = "full"
)

// Light limits (测速省流量: the owner pays by the gigabyte)
const (
	LightMultiBytesPerDest   = 1_000_000
	LightMultiSecondsPerDest = 5
	LightMultiTotalBytes     = 2_000_000
)

// LightSpeedDestinations is the light test's order when a request names none: two CDNs, no video
var LightSpeedDestinations = []string{"cloudflare", "apple"}

// Full limits; DefaultMulti* apply to a full test that names no limit
const (
	DefaultMultiBytesPerDest   = 8_000_000
	MaxMultiBytesPerDest       = 25_000_000
	DefaultMultiSecondsPerDest = 8
	MaxMultiSecondsPerDest     = 20
	DefaultMultiTotalBytes     = 32_000_000
	MaxMultiTotalBytes         = 100_000_000
	maxMultiDestinations       = 8
	multiResolveDeadline       = 10 * time.Second
)

// MultiSpeedRequest is the query of GET /speedtest/multi. Destinations
// are built-in ids (DefaultSpeedDestinations when both lists are empty);
// URLs are extra custom http(s) targets.
type MultiSpeedRequest struct {
	Proxy string
	// Mode is light (empty reads as light) or full
	Mode              string
	Destinations      []string
	URLs              []string
	MaxBytesPerDest   int64
	MaxSecondsPerDest int
	MaxTotalBytes     int64
	// spent counts every byte the test reads, finished or cancelled; sample lifts the light caps to the
	// sampler's own (speed_sampler.go)
	spent  *atomic.Int64
	sample bool
}

// MultiSpeedStart is the `start` event: the node and the limits in force.
type MultiSpeedStart struct {
	Node              string   `json:"node"`
	Mode              string   `json:"mode"`
	Destinations      []string `json:"destinations"`
	MaxBytesPerDest   int64    `json:"maxBytesPerDest"`
	MaxSecondsPerDest int      `json:"maxSecondsPerDest"`
	MaxTotalBytes     int64    `json:"maxTotalBytes"`
}

// DestinationSpeed is one `destination` event. Reason: complete,
// size_cap, time_cap, or budget (the test's total byte budget ran out
// before this one); Error is set when the destination failed.
type DestinationSpeed struct {
	ID              string  `json:"id"`
	Label           string  `json:"label"`
	Kind            string  `json:"kind"`
	URL             string  `json:"url"`
	Bytes           int64   `json:"bytes"`
	TTFBMs          int64   `json:"ttfbMs"`
	ElapsedMs       int64   `json:"elapsedMs"`
	AvgBytesPerSec  float64 `json:"avgBytesPerSec"`
	PeakBytesPerSec float64 `json:"peakBytesPerSec"`
	Reason          string  `json:"reason"`
	Error           string  `json:"error"`
}

// MultiSpeedSummary rolls up the destinations that downloaded something.
// VideoBand: 4k (>= 25 Mbps), 1080p (>= 8), 720p (>= 4), low, or unknown
// when no video destination measured; it uses the slowest video target.
type MultiSpeedSummary struct {
	Tested              int     `json:"tested"`
	Failed              int     `json:"failed"`
	TotalBytes          int64   `json:"totalBytes"`
	MedianBytesPerSec   float64 `json:"medianBytesPerSec"`
	MinBytesPerSec      float64 `json:"minBytesPerSec"`
	VideoMinBytesPerSec float64 `json:"videoMinBytesPerSec"`
	VideoBand           string  `json:"videoBand"`
}

// MultiSpeedResult is the `done` event.
type MultiSpeedResult struct {
	Node string `json:"node"`
	Mode string `json:"mode"`
	// BytesUsed is every byte the test downloaded, failed destinations included
	BytesUsed    int64              `json:"bytesUsed"`
	Destinations []DestinationSpeed `json:"destinations"`
	Summary      MultiSpeedSummary  `json:"summary"`
}

func clampInt64(value, fallback, limit int64) int64 {
	if value <= 0 {
		return fallback
	}
	return min(value, limit)
}

// normalize applies defaults and caps and resolves the destination list.
func (r MultiSpeedRequest) normalize(endpoints speedEndpoints) (MultiSpeedRequest, []speedDestination, error) {
	r.Proxy = strings.TrimSpace(r.Proxy)
	if r.Proxy == "" {
		return r, nil, fmt.Errorf("%w: proxy is required", ErrInvalid)
	}
	ids := r.Destinations
	switch strings.ToLower(strings.TrimSpace(r.Mode)) {
	case "", SpeedModeLight:
		r.Mode = SpeedModeLight
		perDest, seconds, total := int64(LightMultiBytesPerDest), int64(LightMultiSecondsPerDest), int64(LightMultiTotalBytes)
		if r.sample {
			perDest, seconds, total = sampleMaxBytes, int64(sampleSeconds), sampleMaxBytes
		}
		r.MaxBytesPerDest = clampInt64(r.MaxBytesPerDest, perDest, perDest)
		r.MaxSecondsPerDest = int(clampInt64(int64(r.MaxSecondsPerDest), seconds, seconds))
		r.MaxTotalBytes = clampInt64(r.MaxTotalBytes, total, total)
		if len(ids) == 0 && len(r.URLs) == 0 {
			ids = LightSpeedDestinations
		}
	case SpeedModeFull:
		r.Mode = SpeedModeFull
		r.MaxBytesPerDest = clampInt64(r.MaxBytesPerDest, DefaultMultiBytesPerDest, MaxMultiBytesPerDest)
		r.MaxSecondsPerDest = int(clampInt64(int64(r.MaxSecondsPerDest), DefaultMultiSecondsPerDest, MaxMultiSecondsPerDest))
		r.MaxTotalBytes = clampInt64(r.MaxTotalBytes, DefaultMultiTotalBytes, MaxMultiTotalBytes)
		if len(ids) == 0 && len(r.URLs) == 0 {
			ids = DefaultSpeedDestinations
		}
	default:
		return r, nil, fmt.Errorf("%w: mode must be light or full", ErrInvalid)
	}
	builtin := builtinSpeedDestinations(endpoints)
	seen := map[string]bool{}
	targets := []speedDestination{}
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if id == "" || seen[id] {
			continue
		}
		destination, ok := builtin[id]
		if !ok {
			return r, nil, fmt.Errorf("%w: unknown destination %q", ErrInvalid, id)
		}
		seen[id] = true
		targets = append(targets, destination)
	}
	for index, address := range r.URLs {
		address = strings.TrimSpace(address)
		if err := checkSpeedURL(address); err != nil {
			return r, nil, err
		}
		targets = append(targets, speedDestination{ID: "custom-" + strconv.Itoa(index+1), Label: publicSpeedURL(address),
			Kind: SpeedKindCustom, resolve: fixedURL(address)})
	}
	if len(targets) == 0 {
		return r, nil, fmt.Errorf("%w: no destination", ErrInvalid)
	}
	if len(targets) > maxMultiDestinations {
		return r, nil, fmt.Errorf("%w: at most %d destinations", ErrInvalid, maxMultiDestinations)
	}
	return r, targets, nil
}

// MultiSpeedTest runs each destination in turn through one node. started
// is called once the node is known, done after each destination; both run
// on the caller's goroutine. A failing destination is reported in its
// entry; only a canceled context or a setup failure ends the test. A
// finished test is stored as the node's newest manual result.
func (s *Service) MultiSpeedTest(ctx context.Context, request MultiSpeedRequest, started func(MultiSpeedStart), done func(DestinationSpeed)) (MultiSpeedResult, error) {
	defer s.userTest()()
	var spent atomic.Int64
	request.spent = &spent
	result, err := s.multiSpeed(ctx, request, started, done)
	s.recordSpend(ctx, SpeedSourceManual, firstNonEmpty(result.Node, strings.TrimSpace(request.Proxy)), spent.Load())
	if err == nil {
		s.recordSpeed(ctx, result, SpeedSourceManual)
	}
	return result, err
}

// multiSpeed is the test itself; it neither marks a user test nor stores
func (s *Service) multiSpeed(ctx context.Context, request MultiSpeedRequest, started func(MultiSpeedStart), done func(DestinationSpeed)) (MultiSpeedResult, error) {
	if err := s.requireDataplane(); err != nil {
		return MultiSpeedResult{}, err
	}
	endpoints := defaultSpeedEndpoints
	if s.speedEndpoints != nil {
		endpoints = *s.speedEndpoints
	}
	request, targets, err := request.normalize(endpoints)
	if err != nil {
		return MultiSpeedResult{}, err
	}
	if request.spent == nil {
		request.spent = new(atomic.Int64)
	}
	release, err := s.acquireProbe()
	if err != nil {
		return MultiSpeedResult{}, err
	}
	defer release()
	node, err := s.resolveLeaf(ctx, request.Proxy)
	if err != nil {
		return MultiSpeedResult{}, err
	}
	client, closeIdle, err := s.probeClient(ctx, node, 0)
	if err != nil {
		return MultiSpeedResult{}, err
	}
	defer closeIdle()
	if started != nil {
		ids := make([]string, len(targets))
		for index, target := range targets {
			ids[index] = target.ID
		}
		started(MultiSpeedStart{Node: node, Mode: request.Mode, Destinations: ids, MaxBytesPerDest: request.MaxBytesPerDest,
			MaxSecondsPerDest: request.MaxSecondsPerDest, MaxTotalBytes: request.MaxTotalBytes})
	}
	result := MultiSpeedResult{Node: node, Mode: request.Mode, Destinations: make([]DestinationSpeed, 0, len(targets))}
	var used int64
	for _, target := range targets {
		entry := DestinationSpeed{ID: target.ID, Label: target.Label, Kind: target.Kind}
		budget := min(request.MaxBytesPerDest, request.MaxTotalBytes-used)
		if budget <= 0 {
			entry.Reason = "budget"
		} else {
			entry = s.speedOne(ctx, client, target, entry, budget, request)
			if ctx.Err() != nil {
				return MultiSpeedResult{Node: node, Mode: request.Mode, BytesUsed: request.spent.Load()}, ctx.Err()
			}
			used += entry.Bytes
		}
		result.Destinations = append(result.Destinations, entry)
		if done != nil {
			done(entry)
		}
	}
	result.Summary = summarizeSpeeds(result.Destinations)
	result.BytesUsed = request.spent.Load()
	return result, nil
}

// speedOne downloads one destination within budget bytes and seconds.
func (s *Service) speedOne(ctx context.Context, client *http.Client, target speedDestination, entry DestinationSpeed, budget int64, request MultiSpeedRequest) DestinationSpeed {
	seconds := request.MaxSecondsPerDest
	resolveContext, cancelResolve := context.WithTimeout(ctx, multiResolveDeadline)
	address, err := target.resolve(resolveContext, client, budget)
	cancelResolve()
	if err != nil {
		entry.Error = probeErrorText(err)
		return entry
	}
	entry.URL = publicSpeedURL(address)
	total := time.Duration(seconds) * time.Second
	runContext, cancel := context.WithTimeout(ctx, total+speedTestConnectDeadline)
	defer cancel()
	httpRequest, err := http.NewRequestWithContext(runContext, http.MethodGet, address, nil)
	if err != nil {
		entry.Error = probeErrorText(err)
		return entry
	}
	httpRequest.Header.Set("Cache-Control", "no-cache")
	httpRequest.Header.Set("Range", "bytes=0-"+strconv.FormatInt(budget-1, 10))
	begin := time.Now()
	connectTimer := time.AfterFunc(speedTestConnectDeadline, cancel)
	response, err := client.Do(httpRequest)
	connectTimer.Stop()
	if err != nil {
		entry.Error = probeErrorText(err)
		return entry
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		entry.Error = fmt.Sprintf("HTTP %d", response.StatusCode)
		return entry
	}
	measured, err := s.measure(runContext, response.Body, SpeedTestRequest{MaxBytes: budget,
		stable: request.Mode == SpeedModeLight, spent: request.spent}, total,
		SpeedResult{TTFBMs: time.Since(begin).Milliseconds(), Reason: "complete"}, nil)
	if err != nil {
		entry.Error = probeErrorText(err)
		return entry
	}
	entry.Bytes, entry.TTFBMs, entry.ElapsedMs = measured.Bytes, measured.TTFBMs, measured.ElapsedMs
	entry.AvgBytesPerSec, entry.PeakBytesPerSec, entry.Reason = measured.AvgBytesPerSec, measured.PeakBytesPerSec, measured.Reason
	return entry
}

// summarizeSpeeds counts a destination as tested when it downloaded bytes
// without error; budget-skipped ones are neither tested nor failed.
func summarizeSpeeds(entries []DestinationSpeed) MultiSpeedSummary {
	summary := MultiSpeedSummary{VideoBand: "unknown"}
	rates := []float64{}
	videoSeen := false
	for _, entry := range entries {
		summary.TotalBytes += entry.Bytes
		switch {
		case entry.Error != "":
			summary.Failed++
			continue
		case entry.Bytes == 0:
			continue
		}
		summary.Tested++
		rates = append(rates, entry.AvgBytesPerSec)
		if entry.Kind == SpeedKindVideo && (!videoSeen || entry.AvgBytesPerSec < summary.VideoMinBytesPerSec) {
			summary.VideoMinBytesPerSec, videoSeen = entry.AvgBytesPerSec, true
		}
	}
	if len(rates) == 0 {
		return summary
	}
	sort.Float64s(rates)
	summary.MinBytesPerSec = rates[0]
	middle := len(rates) / 2
	summary.MedianBytesPerSec = rates[middle]
	if len(rates)%2 == 0 {
		summary.MedianBytesPerSec = (rates[middle-1] + rates[middle]) / 2
	}
	if videoSeen {
		summary.VideoBand = videoBand(summary.VideoMinBytesPerSec)
	}
	return summary
}

// videoBand maps a download rate to the highest stream it sustains.
func videoBand(bytesPerSec float64) string {
	mbps := bytesPerSec * 8 / 1e6
	switch {
	case mbps >= 25:
		return "4k"
	case mbps >= 8:
		return "1080p"
	case mbps >= 4:
		return "720p"
	default:
		return "low"
	}
}
