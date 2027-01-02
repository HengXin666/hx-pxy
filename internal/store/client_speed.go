package store

import (
	"context"
	"fmt"
	"time"
)

// ClientSpeedHistoryPerNode is how many results a node keeps; older rows are pruned on insert
const ClientSpeedHistoryPerNode = 10

// storeTimeLayout is RFC 3339 in UTC with all nine fraction digits: a fixed width, so tested_at and at order
// as text and compare against a bound formatted the same way
const storeTimeLayout = "2006-01-02T15:04:05.000000000Z07:00"

// ClientSpeedTimeMigration names migration 54.
const ClientSpeedTimeMigration = "client_speed_time_rfc3339"

// formatStoreTime formats a time for tested_at and at
func formatStoreTime(at time.Time) string { return at.UTC().Format(storeTimeLayout) }

// parseStoreTime reads tested_at and at. A row left in the old "Sat 2027-01-02 ..." text (migration 54
// rewrites them) reads as the start of its UTC day, since that text lost the hour; anything else reads as zero
func parseStoreTime(text string) time.Time {
	if at, err := time.Parse(time.RFC3339Nano, text); err == nil {
		return at.UTC()
	}
	if len(text) >= 14 {
		if day, err := time.Parse("2006-01-02", text[4:14]); err == nil {
			return day
		}
	}
	return time.Time{}
}

// ClientSpeedRecord is one stored multi-destination speed result. Destinations is the JSON the caller wrote;
// the latest-per-node list leaves it empty
type ClientSpeedRecord struct {
	ID           int64
	Node         string
	Source       string
	TestedAt     time.Time
	TotalBytes   int64
	MedianBps    float64
	MinBps       float64
	VideoMinBps  float64
	VideoBand    string
	Tested       int
	Failed       int
	Destinations string
}

// PutClientSpeed stores one result and drops the node's rows beyond ClientSpeedHistoryPerNode
/*
多目的地网速按节点落库, 每节点只留最近几条, 自动抽样的当天字节即预算
*/
func (s *Store) PutClientSpeed(ctx context.Context, record ClientSpeedRecord) error {
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("put speed %q: %w", record.Node, err)
	}
	defer func() { _ = transaction.Rollback() }()
	if _, err := transaction.ExecContext(ctx, `
INSERT INTO client_speed_results(node, source, tested_at, total_bytes, median_bps, min_bps, video_min_bps, video_band,
    tested, failed, destinations)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, record.Node, record.Source, formatStoreTime(record.TestedAt),
		record.TotalBytes, record.MedianBps, record.MinBps, record.VideoMinBps, record.VideoBand, record.Tested,
		record.Failed, record.Destinations); err != nil {
		return fmt.Errorf("put speed %q: %w", record.Node, err)
	}
	if _, err := transaction.ExecContext(ctx, `
DELETE FROM client_speed_results WHERE node = ? AND id NOT IN (
    SELECT id FROM client_speed_results WHERE node = ? ORDER BY tested_at DESC, id DESC LIMIT ?)`,
		record.Node, record.Node, ClientSpeedHistoryPerNode); err != nil {
		return fmt.Errorf("prune speed %q: %w", record.Node, err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("put speed %q: %w", record.Node, err)
	}
	return nil
}

// ListLatestClientSpeeds lists each node's newest result, by node name
func (s *Store) ListLatestClientSpeeds(ctx context.Context) ([]ClientSpeedRecord, error) {
	return s.querySpeeds(ctx, `
SELECT id, node, source, tested_at, total_bytes, median_bps, min_bps, video_min_bps, video_band, tested, failed, ''
FROM client_speed_results r WHERE id = (
    SELECT id FROM client_speed_results WHERE node = r.node ORDER BY tested_at DESC, id DESC LIMIT 1)
ORDER BY node`)
}

// ListClientSpeedHistory lists one node's results, newest first
func (s *Store) ListClientSpeedHistory(ctx context.Context, node string) ([]ClientSpeedRecord, error) {
	return s.querySpeeds(ctx, `
SELECT id, node, source, tested_at, total_bytes, median_bps, min_bps, video_min_bps, video_band, tested, failed,
    destinations
FROM client_speed_results WHERE node = ? ORDER BY tested_at DESC, id DESC LIMIT ?`, node, ClientSpeedHistoryPerNode)
}

// ClientSpeedBytesSince sums the bytes the results of one source downloaded since a time
func (s *Store) ClientSpeedBytesSince(ctx context.Context, source string, since time.Time) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx, `
SELECT COALESCE(SUM(total_bytes), 0) FROM client_speed_results WHERE source = ? AND tested_at >= ?`,
		source, formatStoreTime(since)).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("sum speed bytes: %w", err)
	}
	return total, nil
}

func (s *Store) querySpeeds(ctx context.Context, query string, args ...any) ([]ClientSpeedRecord, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list speeds: %w", err)
	}
	defer rows.Close()
	records := []ClientSpeedRecord{}
	for rows.Next() {
		var record ClientSpeedRecord
		var tested string
		if err := rows.Scan(&record.ID, &record.Node, &record.Source, &tested, &record.TotalBytes, &record.MedianBps,
			&record.MinBps, &record.VideoMinBps, &record.VideoBand, &record.Tested, &record.Failed,
			&record.Destinations); err != nil {
			return nil, fmt.Errorf("scan speed: %w", err)
		}
		record.TestedAt = parseStoreTime(tested)
		records = append(records, record)
	}
	return records, rows.Err()
}
