package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Speed test (网速测试): download a test file through one node via the probe
// listener (probe.go) and report the rate while it runs. Bounded three ways:
// a byte cap, a time cap, and the caller's context (closing the stream
// cancels it). One test at a time, shared with real latency.
// See .agents/notes/implemented/feature/2026-12-19-client-tests-and-rule-groups.md.

const (
	DefaultSpeedTestURL      = "https://speed.cloudflare.com/__down?bytes=25000000"
	DefaultSpeedTestBytes    = 25_000_000
	MaxSpeedTestBytes        = 200_000_000
	DefaultSpeedTestSeconds  = 15
	MaxSpeedTestSeconds      = 60
	speedTestSampleEvery     = 250 * time.Millisecond
	speedTestConnectDeadline = 15 * time.Second
)

// SpeedTestRequest is the query of GET /speedtest. Proxy is required; a
// group means its current proxy.
type SpeedTestRequest struct {
	Proxy      string
	URL        string
	MaxBytes   int64
	MaxSeconds int
}

// SpeedTestStart is the `start` event: the proxy actually tested and the
// limits after defaults and caps.
type SpeedTestStart struct {
	Node       string `json:"node"`
	URL        string `json:"url"`
	MaxBytes   int64  `json:"maxBytes"`
	MaxSeconds int    `json:"maxSeconds"`
}

// SpeedSample is one `progress` event.
type SpeedSample struct {
	Bytes          int64   `json:"bytes"`
	ElapsedMs      int64   `json:"elapsedMs"`
	BytesPerSec    float64 `json:"bytesPerSec"`
	AvgBytesPerSec float64 `json:"avgBytesPerSec"`
}

// SpeedResult is the `done` event. Reason: complete (the file ended),
// size_cap, time_cap.
type SpeedResult struct {
	Node            string  `json:"node"`
	URL             string  `json:"url"`
	Bytes           int64   `json:"bytes"`
	ElapsedMs       int64   `json:"elapsedMs"`
	TTFBMs          int64   `json:"ttfbMs"`
	AvgBytesPerSec  float64 `json:"avgBytesPerSec"`
	PeakBytesPerSec float64 `json:"peakBytesPerSec"`
	Reason          string  `json:"reason"`
}

func (r SpeedTestRequest) normalize() (SpeedTestRequest, error) {
	r.Proxy = strings.TrimSpace(r.Proxy)
	if r.Proxy == "" {
		return r, fmt.Errorf("%w: proxy is required", ErrInvalid)
	}
	r.URL = strings.TrimSpace(r.URL)
	if r.URL == "" {
		r.URL = DefaultSpeedTestURL
	}
	parsed, err := url.Parse(r.URL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return r, fmt.Errorf("%w: url must be http or https", ErrInvalid)
	}
	if r.MaxBytes <= 0 {
		r.MaxBytes = DefaultSpeedTestBytes
	}
	if r.MaxBytes > MaxSpeedTestBytes {
		r.MaxBytes = MaxSpeedTestBytes
	}
	if r.MaxSeconds <= 0 {
		r.MaxSeconds = DefaultSpeedTestSeconds
	}
	if r.MaxSeconds > MaxSpeedTestSeconds {
		r.MaxSeconds = MaxSpeedTestSeconds
	}
	return r, nil
}

// SpeedTest runs one download. started is called once the node is known,
// sample about every 250 ms; both run on the caller's goroutine.
func (s *Service) SpeedTest(ctx context.Context, request SpeedTestRequest, started func(SpeedTestStart), sample func(SpeedSample)) (SpeedResult, error) {
	if err := s.requireDataplane(); err != nil {
		return SpeedResult{}, err
	}
	request, err := request.normalize()
	if err != nil {
		return SpeedResult{}, err
	}
	release, err := s.acquireProbe()
	if err != nil {
		return SpeedResult{}, err
	}
	defer release()
	node, err := s.resolveLeaf(ctx, request.Proxy)
	if err != nil {
		return SpeedResult{}, err
	}
	total := time.Duration(request.MaxSeconds) * time.Second
	client, closeIdle, err := s.probeClient(ctx, node, 0)
	if err != nil {
		return SpeedResult{}, err
	}
	defer closeIdle()
	if started != nil {
		started(SpeedTestStart{Node: node, URL: request.URL, MaxBytes: request.MaxBytes, MaxSeconds: request.MaxSeconds})
	}
	runContext, cancel := context.WithTimeout(ctx, total+speedTestConnectDeadline)
	defer cancel()
	httpRequest, err := http.NewRequestWithContext(runContext, http.MethodGet, request.URL, nil)
	if err != nil {
		return SpeedResult{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	httpRequest.Header.Set("Cache-Control", "no-cache")
	begin := time.Now()
	connectTimer := time.AfterFunc(speedTestConnectDeadline, cancel)
	response, err := client.Do(httpRequest)
	connectTimer.Stop()
	if err != nil {
		return SpeedResult{}, speedTestFailed(ctx, err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return SpeedResult{}, &SpeedTestError{Reason: fmt.Sprintf("HTTP %d", response.StatusCode)}
	}
	result := SpeedResult{Node: node, URL: request.URL, TTFBMs: time.Since(begin).Milliseconds(), Reason: "complete"}
	return s.measure(ctx, response.Body, request, total, result, sample)
}

func (s *Service) measure(ctx context.Context, body io.Reader, request SpeedTestRequest, total time.Duration, result SpeedResult, sample func(SpeedSample)) (SpeedResult, error) {
	buffer := make([]byte, 64<<10)
	start := time.Now()
	lastAt, lastBytes := start, int64(0)
	for {
		if ctx.Err() != nil {
			return SpeedResult{}, ctx.Err()
		}
		count, readErr := body.Read(buffer)
		result.Bytes += int64(count)
		now := time.Now()
		if window := now.Sub(lastAt); window >= speedTestSampleEvery {
			rate := float64(result.Bytes-lastBytes) / window.Seconds()
			if rate > result.PeakBytesPerSec {
				result.PeakBytesPerSec = rate
			}
			if sample != nil {
				sample(SpeedSample{Bytes: result.Bytes, ElapsedMs: now.Sub(start).Milliseconds(), BytesPerSec: rate,
					AvgBytesPerSec: float64(result.Bytes) / now.Sub(start).Seconds()})
			}
			lastAt, lastBytes = now, result.Bytes
		}
		if result.Bytes >= request.MaxBytes {
			result.Reason = "size_cap"
			break
		}
		if now.Sub(start) >= total {
			result.Reason = "time_cap"
			break
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			if result.Bytes > 0 && ctx.Err() == nil {
				result.Reason = "time_cap" // the run deadline cut the body
				break
			}
			return SpeedResult{}, speedTestFailed(ctx, readErr)
		}
	}
	elapsed := time.Since(start)
	result.ElapsedMs = elapsed.Milliseconds()
	if elapsed > 0 {
		result.AvgBytesPerSec = float64(result.Bytes) / elapsed.Seconds()
	}
	if result.PeakBytesPerSec < result.AvgBytesPerSec {
		result.PeakBytesPerSec = result.AvgBytesPerSec
	}
	return result, nil
}

// SpeedTestError is a test that ran but failed at the far end (the node or
// the test server); the stream reports it as an `error` event.
type SpeedTestError struct{ Reason string }

func (e *SpeedTestError) Error() string { return "speed test failed: " + e.Reason }

func speedTestFailed(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return &SpeedTestError{Reason: probeErrorText(err)}
}
