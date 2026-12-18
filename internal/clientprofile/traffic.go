package clientprofile

import (
	"context"
	"sync"
	"time"
)

// trafficReuse is how long one connections snapshot serves every caller;
// with it, any number of open streams cost one controller call per second.
const trafficReuse = 900 * time.Millisecond

// Traffic is one `traffic` event: bytes per second.
type Traffic struct {
	Up   int64 `json:"up"`
	Down int64 `json:"down"`
}

type connectionTotals struct{ upload, download int64 }

// trafficCache derives speeds from two consecutive controller snapshots.
type trafficCache struct {
	mu       sync.Mutex
	at       time.Time
	snapshot ConnectionsSnapshot
	rate     Traffic
	previous map[string]connectionTotals
}

// Connections is GET /connections with per-connection speeds.
func (s *Service) Connections(ctx context.Context) (ConnectionsSnapshot, error) {
	snapshot, _, err := s.sample(ctx)
	return snapshot, err
}

// Traffic is the current up/down rate.
func (s *Service) Traffic(ctx context.Context) (Traffic, error) {
	_, rate, err := s.sample(ctx)
	return rate, err
}

func (s *Service) sample(ctx context.Context) (ConnectionsSnapshot, Traffic, error) {
	if err := s.requireDataplane(); err != nil {
		return ConnectionsSnapshot{}, Traffic{}, err
	}
	cache := &s.traffic
	cache.mu.Lock()
	defer cache.mu.Unlock()
	now := s.now()
	if !cache.at.IsZero() && now.Sub(cache.at) < trafficReuse {
		return copySnapshot(cache.snapshot), cache.rate, nil
	}
	fresh, err := s.dataplane.Connections(ctx)
	if err != nil {
		return ConnectionsSnapshot{}, Traffic{}, err
	}
	elapsed := now.Sub(cache.at).Seconds()
	rate := Traffic{}
	if !cache.at.IsZero() && elapsed > 0 {
		rate.Up = perSecond(fresh.UploadTotal-cache.snapshot.UploadTotal, elapsed)
		rate.Down = perSecond(fresh.DownloadTotal-cache.snapshot.DownloadTotal, elapsed)
	}
	totals := make(map[string]connectionTotals, len(fresh.Items))
	for index := range fresh.Items {
		item := &fresh.Items[index]
		if before, seen := cache.previous[item.ID]; seen && elapsed > 0 {
			item.UpSpeed = perSecond(item.Upload-before.upload, elapsed)
			item.DownSpeed = perSecond(item.Download-before.download, elapsed)
		}
		totals[item.ID] = connectionTotals{upload: item.Upload, download: item.Download}
	}
	cache.at, cache.snapshot, cache.rate, cache.previous = now, fresh, rate, totals
	return copySnapshot(fresh), rate, nil
}

func perSecond(delta int64, seconds float64) int64 {
	if delta <= 0 {
		return 0
	}
	return int64(float64(delta) / seconds)
}

func copySnapshot(snapshot ConnectionsSnapshot) ConnectionsSnapshot {
	snapshot.Items = append([]Connection{}, snapshot.Items...)
	return snapshot
}
