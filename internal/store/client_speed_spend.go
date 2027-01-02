package store

import (
	"context"
	"fmt"
	"time"
)

// ClientSpeedSpendMigration names migration 53.
const ClientSpeedSpendMigration = "client_speed_spend"

// clientSpeedSpendKeep is how long spend rows stay; a month's total needs at most the last 31 days
const clientSpeedSpendKeep = 62 * 24 * time.Hour

// spendTimeLayout has a fixed width so at orders as text
const spendTimeLayout = "2006-01-02T15:04:05.000000000Z"

// ClientSpeedSpend is the bytes one speed test downloaded, finished or cancelled. Subscription is the profile
// the node came from, empty when unknown
type ClientSpeedSpend struct {
	At           time.Time
	Source       string
	Node         string
	Subscription string
	Bytes        int64
}

// ClientSpeedSpendFilter picks spend rows: since a time, of one source when Source is set, of one subscription
// when BySubscription is set (Subscription may be empty then: the unknown one)
type ClientSpeedSpendFilter struct {
	Since          time.Time
	Source         string
	BySubscription bool
	Subscription   string
}

// AddClientSpeedSpend records one test's bytes and prunes rows older than clientSpeedSpendKeep
/*
测速流量账本: 每次测速 (含被取消的) 实际下载的字节, 自动抽样按月预算, 界面显示测速用量
.agents/notes/implemented/feature/2027-01-02-speed-frugal.md
*/
func (s *Store) AddClientSpeedSpend(ctx context.Context, spend ClientSpeedSpend) error {
	if spend.Bytes <= 0 {
		return nil
	}
	at := spend.At.UTC()
	if _, err := s.db.ExecContext(ctx, `
INSERT INTO client_speed_spend(at, source, node, subscription, bytes) VALUES (?, ?, ?, ?, ?)`,
		at.Format(spendTimeLayout), spend.Source, spend.Node, spend.Subscription, spend.Bytes); err != nil {
		return fmt.Errorf("add speed spend: %w", err)
	}
	if _, err := s.db.ExecContext(ctx, `DELETE FROM client_speed_spend WHERE at < ?`,
		at.Add(-clientSpeedSpendKeep).Format(spendTimeLayout)); err != nil {
		return fmt.Errorf("prune speed spend: %w", err)
	}
	return nil
}

// ClientSpeedSpent sums the bytes of the rows the filter picks
func (s *Store) ClientSpeedSpent(ctx context.Context, filter ClientSpeedSpendFilter) (int64, error) {
	query := `SELECT COALESCE(SUM(bytes), 0) FROM client_speed_spend WHERE at >= ?`
	args := []any{filter.Since.UTC().Format(spendTimeLayout)}
	if filter.Source != "" {
		query += ` AND source = ?`
		args = append(args, filter.Source)
	}
	if filter.BySubscription {
		query += ` AND subscription = ?`
		args = append(args, filter.Subscription)
	}
	var total int64
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("sum speed spend: %w", err)
	}
	return total, nil
}

// ClientSpeedSpentBySubscription sums the bytes since a time per subscription
func (s *Store) ClientSpeedSpentBySubscription(ctx context.Context, since time.Time) (map[string]int64, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT subscription, SUM(bytes) FROM client_speed_spend WHERE at >= ? GROUP BY subscription`,
		since.UTC().Format(spendTimeLayout))
	if err != nil {
		return nil, fmt.Errorf("sum speed spend: %w", err)
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var subscription string
		var total int64
		if err := rows.Scan(&subscription, &total); err != nil {
			return nil, fmt.Errorf("scan speed spend: %w", err)
		}
		out[subscription] = total
	}
	return out, rows.Err()
}

// ClientSpeedSpendNodes lists the nodes one source spent bytes on since a time
func (s *Store) ClientSpeedSpendNodes(ctx context.Context, source string, since time.Time) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT node FROM client_speed_spend WHERE source = ? AND at >= ?`,
		source, since.UTC().Format(spendTimeLayout))
	if err != nil {
		return nil, fmt.Errorf("list speed spend nodes: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var node string
		if err := rows.Scan(&node); err != nil {
			return nil, fmt.Errorf("scan speed spend: %w", err)
		}
		out[node] = true
	}
	return out, rows.Err()
}
