package listener

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/HengXin666/hx-pxy/internal/metrics"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// UsageReader is the traffic side of 被谁使用: per-listener counters and when
// shared-inbound members began to be counted on their own.
type UsageReader interface {
	ListListenerUsage(context.Context) ([]store.ListenerUsageRecord, error)
	SharedMemberTrackingSince(context.Context) (time.Time, error)
}

// Usage is one listener's lifetime traffic and last use. TrackedSince is
// when its traffic started to be counted: its creation, or for a
// shared-inbound member the upgrade that began counting members. A nil
// LastUsedAt means no connection since TrackedSince, never "never".
type Usage struct {
	ListenerID        string     `json:"listener_id"`
	UploadBytes       int64      `json:"upload_bytes"`
	DownloadBytes     int64      `json:"download_bytes"`
	Connections       int64      `json:"connections"`
	ActiveConnections int64      `json:"active_connections"`
	LastUsedAt        *time.Time `json:"last_used_at"`
	TrackedSince      time.Time  `json:"tracked_since"`
	// Consumers are the programs that connected through it since the daemon started, most recent first
	Consumers []metrics.Consumer `json:"consumers"`
}

// ConsumerSource is the traffic collector's memory of who dialed each listener.
type ConsumerSource interface {
	ListenerConsumers() map[string][]metrics.Consumer
}

// unused reports whether nothing used the listener in the idleDays before
// now, and its traffic was counted for all of them. idleDays 0 means no use
// since TrackedSince.
func (u Usage) unused(now time.Time, idleDays int) bool {
	if u.ActiveConnections > 0 {
		return false
	}
	cutoff := now.Add(-time.Duration(idleDays) * 24 * time.Hour)
	if u.TrackedSince.After(cutoff) {
		return false
	}
	return u.LastUsedAt == nil || (idleDays > 0 && u.LastUsedAt.Before(cutoff))
}

// UsageService answers which listeners are still used and deletes the ones
// the owner ticked after the daemon re-checks that they are idle.
type UsageService struct {
	listeners *Service
	usage     UsageReader
	consumers ConsumerSource
}

// SetConsumers adds who uses each listener to Usage.
func (s *UsageService) SetConsumers(source ConsumerSource) { s.consumers = source }

func NewUsageService(listeners *Service, usage UsageReader) (*UsageService, error) {
	if listeners == nil || usage == nil {
		return nil, errors.New("listener usage needs the listener service and the traffic store")
	}
	return &UsageService{listeners: listeners, usage: usage}, nil
}

// Usage lists every listener with its counters, in listener order.
/*
监听器「最近使用」: 记账起点之后没有连接才叫从未, 删除前守护进程复核闲置
.agents/notes/implemented/feature/2027-01-01-listener-used-by.md
*/
func (s *UsageService) Usage(ctx context.Context) ([]Usage, time.Time, error) {
	records, err := s.listeners.repository.ListListeners(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	usage, since, err := s.byListener(ctx, records)
	if err != nil {
		return nil, time.Time{}, err
	}
	var consumers map[string][]metrics.Consumer
	if s.consumers != nil {
		consumers = s.consumers.ListenerConsumers()
	}
	out := make([]Usage, 0, len(records))
	for _, record := range records {
		item := usage[record.ID]
		item.Consumers = consumers[record.ID]
		if item.Consumers == nil {
			item.Consumers = []metrics.Consumer{}
		}
		out = append(out, item)
	}
	return out, since, nil
}

func (s *UsageService) byListener(ctx context.Context, records []store.ListenerRecord) (map[string]Usage, time.Time, error) {
	rows, err := s.usage.ListListenerUsage(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	since, err := s.usage.SharedMemberTrackingSince(ctx)
	if err != nil {
		return nil, time.Time{}, err
	}
	counters := make(map[string]store.ListenerUsageRecord, len(rows))
	for _, row := range rows {
		counters[row.ListenerID] = row
	}
	out := make(map[string]Usage, len(records))
	for _, record := range records {
		row := counters[record.ID]
		item := Usage{
			ListenerID: record.ID, UploadBytes: row.UploadBytes, DownloadBytes: row.DownloadBytes,
			Connections: row.ConnectionCount, ActiveConnections: row.ActiveConnections, TrackedSince: record.CreatedAt.UTC(),
		}
		if SharedInboundOwnerOf(record) != "" && !IsSharedInboundAggregate(record) && since.After(item.TrackedSince) {
			item.TrackedSince = since.UTC()
		}
		if !row.LastUsedAt.IsZero() {
			at := row.LastUsedAt.UTC()
			item.LastUsedAt = &at
		}
		out[record.ID] = item
	}
	return out, since, nil
}

// DeleteUnused deletes the ticked listeners when every one is unused for
// idleDays (0: no use since its counting began) and is not a shared port's
// carrier. Any other id refuses the whole batch, so a list the owner read
// before someone started using a listener never deletes it. One apply.
func (s *UsageService) DeleteUnused(ctx context.Context, ids []string, idleDays int) ([]Usage, error) {
	if len(ids) == 0 {
		return nil, fmt.Errorf("%w: no listener ids", ErrInvalid)
	}
	if idleDays < 0 || idleDays > 3650 {
		return nil, fmt.Errorf("%w: idle_days must be 0..3650", ErrInvalid)
	}
	records, err := s.listeners.repository.ListListeners(ctx)
	if err != nil {
		return nil, err
	}
	usage, _, err := s.byListener(ctx, records)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]store.ListenerRecord, len(records))
	for _, record := range records {
		byID[record.ID] = record
	}
	now := s.listeners.now()
	rows := make([]store.ListenerRecord, 0, len(ids))
	targets := make([]Usage, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		record, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("%w: listener %s does not exist", ErrInvalid, id)
		}
		if IsSharedInboundAggregate(record) {
			return nil, fmt.Errorf("%w: listener %s is the shared port, not a service", ErrInvalid, record.Name)
		}
		if !usage[id].unused(now, idleDays) {
			return nil, fmt.Errorf("%w: listener %s was used in the last %d days or has not been counted that long", ErrInvalid, record.Name, idleDays)
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		rows = append(rows, record)
		targets = append(targets, usage[id])
	}
	deleted, err := s.listeners.deleteAndApply(ctx, rows)
	return targets[:deleted], err
}
