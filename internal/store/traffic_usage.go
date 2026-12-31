package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// TrafficLastUsedMigration is the migration that added last_used_at; its
// applied_at is when shared-inbound members began to be counted on their own.
const TrafficLastUsedMigration = "traffic_last_used"

// ListenerUsageRecord is one listener's lifetime counters and the last
// minute a connection was seen on it (zero when never).
type ListenerUsageRecord struct {
	ListenerID        string
	UploadBytes       int64
	DownloadBytes     int64
	ConnectionCount   int64
	ActiveConnections int64
	LastUsedAt        time.Time
}

// lastUsed is the last_used_at a flush writes: its stamp when it carried a
// connection, otherwise empty so the stored value stays.
func lastUsed(write TrafficWrite, stamp string) string {
	if write.UploadBytes > 0 || write.DownloadBytes > 0 || write.ConnectionCount > 0 || write.ActiveConnections > 0 {
		return stamp
	}
	return ""
}

// ListListenerUsage reads the counters of every listener that ever had a
// connection. Rows only exist for listeners that still exist (the delete
// trigger drops them), so the result is bounded by the listener count.
/*
中转页「最近使用」: 每个监听器的累计与最近一次有连接的时间
.agents/notes/implemented/feature/2027-01-01-listener-used-by.md
*/
func (s *Store) ListListenerUsage(ctx context.Context) ([]ListenerUsageRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT resource_id, upload_bytes, download_bytes, connection_count, active_connections, last_used_at
FROM traffic_totals WHERE resource_type = 'listener'
ORDER BY resource_id
`)
	if err != nil {
		return nil, fmt.Errorf("list listener usage: %w", err)
	}
	defer rows.Close()
	records := make([]ListenerUsageRecord, 0)
	for rows.Next() {
		var record ListenerUsageRecord
		var lastUsedAt string
		if err := rows.Scan(&record.ListenerID, &record.UploadBytes, &record.DownloadBytes,
			&record.ConnectionCount, &record.ActiveConnections, &lastUsedAt); err != nil {
			return nil, fmt.Errorf("scan listener usage: %w", err)
		}
		if lastUsedAt != "" {
			if record.LastUsedAt, err = time.Parse(time.RFC3339Nano, lastUsedAt); err != nil {
				return nil, fmt.Errorf("parse listener last use: %w", err)
			}
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate listener usage: %w", err)
	}
	return records, nil
}

// SharedMemberTrackingSince is when this database began counting
// shared-inbound members on their own: before it, their traffic went only to
// the shared port, so "never used" can only be claimed after it.
func (s *Store) SharedMemberTrackingSince(ctx context.Context) (time.Time, error) {
	var appliedAt string
	err := s.db.QueryRowContext(ctx, `SELECT applied_at FROM schema_migrations WHERE name = ?`, TrafficLastUsedMigration).Scan(&appliedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, errors.New("listener usage tracking is not migrated")
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("read listener usage tracking start: %w", err)
	}
	at, err := time.Parse(time.RFC3339Nano, appliedAt)
	if err != nil {
		return time.Time{}, fmt.Errorf("parse listener usage tracking start: %w", err)
	}
	return at, nil
}
