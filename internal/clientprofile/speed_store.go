package clientprofile

import (
	"context"
	"encoding/json"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// Speed result sources
const (
	SpeedSourceManual = "manual"
	SpeedSourceAuto   = "auto"
)

// speedWriteDeadline bounds the write after a test, which runs even when the caller already went away
const speedWriteDeadline = 5 * time.Second

// SpeedStore keeps multi-destination speed results per node (store/client_speed.go)
type SpeedStore interface {
	PutClientSpeed(context.Context, store.ClientSpeedRecord) error
	ListLatestClientSpeeds(context.Context) ([]store.ClientSpeedRecord, error)
	ListClientSpeedHistory(context.Context, string) ([]store.ClientSpeedRecord, error)
	AddClientSpeedSpend(context.Context, store.ClientSpeedSpend) error
	ClientSpeedSpent(context.Context, store.ClientSpeedSpendFilter) (int64, error)
	ClientSpeedSpentBySubscription(context.Context, time.Time) (map[string]int64, error)
	ClientSpeedSpendNodes(context.Context, string, time.Time) (map[string]bool, error)
}

// WithSpeedStore keeps speed results and test traffic and runs the automatic sampler loop, which stays off
// until the owner turns it on
func WithSpeedStore(records SpeedStore) Option {
	return func(s *Service) { s.speed = newSpeedSampler(records) }
}

// NodeSpeed is one stored result of a node; Destinations is set only in a node's history
type NodeSpeed struct {
	Node                string             `json:"node"`
	Source              string             `json:"source"`
	TestedAt            time.Time          `json:"testedAt"`
	TotalBytes          int64              `json:"totalBytes"`
	MedianBytesPerSec   float64            `json:"medianBytesPerSec"`
	MinBytesPerSec      float64            `json:"minBytesPerSec"`
	VideoMinBytesPerSec float64            `json:"videoMinBytesPerSec"`
	VideoBand           string             `json:"videoBand"`
	Tested              int                `json:"tested"`
	Failed              int                `json:"failed"`
	Destinations        []DestinationSpeed `json:"destinations,omitempty"`
}

// recordSpeed stores a finished test; a failure is logged, not returned, since the test itself succeeded
func (s *Service) recordSpeed(ctx context.Context, result MultiSpeedResult, source string) {
	if s.speed == nil || result.Node == "" {
		return
	}
	destinations, err := json.Marshal(result.Destinations)
	if err != nil {
		return
	}
	writeContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), speedWriteDeadline)
	defer cancel()
	summary := result.Summary
	err = s.speed.store.PutClientSpeed(writeContext, store.ClientSpeedRecord{Node: result.Node, Source: source,
		TestedAt: s.now().UTC(), TotalBytes: summary.TotalBytes, MedianBps: summary.MedianBytesPerSec,
		MinBps: summary.MinBytesPerSec, VideoMinBps: summary.VideoMinBytesPerSec, VideoBand: summary.VideoBand,
		Tested: summary.Tested, Failed: summary.Failed, Destinations: string(destinations)})
	if err != nil {
		s.logger.Warn("store speed result failed", "component", "clientprofile", "node", result.Node, "error", err)
	}
}

// NodeSpeeds is each node's newest result, by node name; empty without a speed store
func (s *Service) NodeSpeeds(ctx context.Context) (map[string]NodeSpeed, error) {
	out := map[string]NodeSpeed{}
	if s.speed == nil {
		return out, nil
	}
	records, err := s.speed.store.ListLatestClientSpeeds(ctx)
	if err != nil {
		return nil, err
	}
	for _, record := range records {
		out[record.Node] = speedOf(record)
	}
	return out, nil
}

// SpeedHistory is one node's stored results, newest first
func (s *Service) SpeedHistory(ctx context.Context, node string) ([]NodeSpeed, error) {
	if s.speed == nil {
		return []NodeSpeed{}, nil
	}
	records, err := s.speed.store.ListClientSpeedHistory(ctx, node)
	if err != nil {
		return nil, err
	}
	out := make([]NodeSpeed, 0, len(records))
	for _, record := range records {
		speed := speedOf(record)
		_ = json.Unmarshal([]byte(record.Destinations), &speed.Destinations)
		out = append(out, speed)
	}
	return out, nil
}

// TestNodeSpeed is the board's test now: a light test unless mode is full, through one node, stored as manual
func (s *Service) TestNodeSpeed(ctx context.Context, node, mode string) (MultiSpeedResult, error) {
	return s.MultiSpeedTest(ctx, MultiSpeedRequest{Proxy: node, Mode: mode}, nil, nil)
}

// recordSpend books the bytes one test read against the active subscription; a failure is logged
func (s *Service) recordSpend(ctx context.Context, source, node string, bytes int64) {
	if s.speed == nil || bytes <= 0 {
		return
	}
	writeContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), speedWriteDeadline)
	defer cancel()
	subscription := ""
	if settings, err := s.Settings(writeContext); err == nil {
		subscription = settings.ActiveProfile
	}
	if err := s.speed.store.AddClientSpeedSpend(writeContext, store.ClientSpeedSpend{At: s.now().UTC(), Source: source,
		Node: node, Subscription: subscription, Bytes: bytes}); err != nil {
		s.logger.Warn("store speed spend failed", "component", "clientprofile", "node", node, "error", err)
	}
}

func speedOf(record store.ClientSpeedRecord) NodeSpeed {
	return NodeSpeed{Node: record.Node, Source: record.Source, TestedAt: record.TestedAt, TotalBytes: record.TotalBytes,
		MedianBytesPerSec: record.MedianBps, MinBytesPerSec: record.MinBps, VideoMinBytesPerSec: record.VideoMinBps,
		VideoBand: record.VideoBand, Tested: record.Tested, Failed: record.Failed}
}
