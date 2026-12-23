package store

import (
	"context"
	"fmt"
)

// NodeSourceCount is one subscription's share of the node inventory, by
// lifecycle state, counted over its active snapshot.
type NodeSourceCount struct {
	SourceID string
	Total    int
	States   map[string]int
}

// CountNodesBySource answers, per subscription, how many nodes its active
// snapshot carries and in which lifecycle states, so the 节点 page can show a
// pool of thousands as one row and fetch its members only when opened. A node
// carried by two sources counts in both.
func (s *Store) CountNodesBySource(ctx context.Context) ([]NodeSourceCount, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT sn.subscription_id, n.lifecycle_state, COUNT(DISTINCT n.id)
FROM subscription_nodes sn
JOIN subscription_snapshots ss ON ss.id = sn.snapshot_id AND ss.status = 'active'
JOIN nodes n ON n.id = sn.node_id
GROUP BY sn.subscription_id, n.lifecycle_state
ORDER BY sn.subscription_id`)
	if err != nil {
		return nil, fmt.Errorf("count nodes by source: %w", err)
	}
	defer rows.Close()
	out := make([]NodeSourceCount, 0)
	for rows.Next() {
		var (
			source, state string
			count         int
		)
		if err := rows.Scan(&source, &state, &count); err != nil {
			return nil, fmt.Errorf("scan node source count: %w", err)
		}
		if len(out) == 0 || out[len(out)-1].SourceID != source {
			out = append(out, NodeSourceCount{SourceID: source, States: map[string]int{}})
		}
		last := &out[len(out)-1]
		last.Total += count
		last.States[state] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate node source counts: %w", err)
	}
	return out, nil
}
