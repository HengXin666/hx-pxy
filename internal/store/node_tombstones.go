package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// NodeTombstonesMigration names migration 52.
const NodeTombstonesMigration = "node_tombstones"

// ErrNodeReferenced: a listener still points at the node, so it is not deleted.
var ErrNodeReferenced = errors.New("node is referenced by a listener")

// nodeFactsChunk bounds one IN (...) list.
const nodeFactsChunk = 500

// NodeCleanupFacts is what a cleanup needs to know about one node beyond its
// row: where it came from, the listeners bound to it, and its last traffic.
type NodeCleanupFacts struct {
	Origin      string
	OriginRef   string
	ListenerIDs []string
	LastUsedAt  *time.Time
}

// NodeTombstoneRecord is a node a confirmed cleanup deleted.
type NodeTombstoneRecord struct {
	NodeID       string
	Fingerprint  string
	DisplayName  string
	Protocol     string
	Origin       string
	OriginRef    string
	Reason       string
	PlanID       string
	SourceResult string
	CreatedAt    time.Time
}

type tombstoneLink struct {
	SubscriptionID string `json:"subscription_id"`
	SnapshotID     string `json:"snapshot_id"`
	SourceName     string `json:"source_name"`
}

/*
死节点清理执行: 墓碑, 刷新不复活, 可撤销
.agents/notes/implemented/feature/2027-01-02-node-dead-cleanup.md
*/
func (s *Store) NodeCleanupFacts(ctx context.Context, nodeIDs []string) (map[string]NodeCleanupFacts, error) {
	facts := make(map[string]NodeCleanupFacts, len(nodeIDs))
	for start := 0; start < len(nodeIDs); start += nodeFactsChunk {
		end := min(start+nodeFactsChunk, len(nodeIDs))
		if err := s.nodeCleanupFactsChunk(ctx, nodeIDs[start:end], facts); err != nil {
			return nil, err
		}
	}
	return facts, nil
}

func (s *Store) nodeCleanupFactsChunk(ctx context.Context, ids []string, facts map[string]NodeCleanupFacts) error {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	arguments := make([]any, len(ids))
	for index, id := range ids {
		arguments[index] = id
	}
	rows, err := s.db.QueryContext(ctx, `
SELECT n.id, n.origin, n.origin_ref, COALESCE(t.last_used_at, '')
FROM nodes n
LEFT JOIN traffic_totals t ON t.resource_type = 'node' AND t.resource_id = n.id
WHERE n.id IN (`+placeholders+`)`, arguments...)
	if err != nil {
		return fmt.Errorf("read node cleanup facts: %w", err)
	}
	for rows.Next() {
		var id, lastUsed string
		var fact NodeCleanupFacts
		if err := rows.Scan(&id, &fact.Origin, &fact.OriginRef, &lastUsed); err != nil {
			rows.Close()
			return fmt.Errorf("scan node cleanup facts: %w", err)
		}
		if lastUsed != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, lastUsed); err == nil {
				fact.LastUsedAt = &parsed
			}
		}
		fact.ListenerIDs = []string{}
		facts[id] = fact
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close node cleanup facts: %w", err)
	}
	listeners, err := s.db.QueryContext(ctx, `
SELECT node_id, id FROM listeners WHERE node_id IN (`+placeholders+`) ORDER BY id`, arguments...)
	if err != nil {
		return fmt.Errorf("read node listeners: %w", err)
	}
	defer listeners.Close()
	for listeners.Next() {
		var nodeID, listenerID string
		if err := listeners.Scan(&nodeID, &listenerID); err != nil {
			return fmt.Errorf("scan node listener: %w", err)
		}
		fact := facts[nodeID]
		fact.ListenerIDs = append(fact.ListenerIDs, listenerID)
		facts[nodeID] = fact
	}
	return listeners.Err()
}

// TombstoneNode deletes one node and keeps what undo needs, in one
// transaction. A node a listener points at is refused with ErrNodeReferenced;
// a node already gone answers ErrNotFound.
func (s *Store) TombstoneNode(ctx context.Context, nodeID, reason, planID string, now time.Time) (NodeTombstoneRecord, error) {
	transaction, err := s.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return NodeTombstoneRecord{}, fmt.Errorf("begin node tombstone: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	record := NodeTombstoneRecord{NodeID: nodeID, Reason: reason, PlanID: planID, CreatedAt: now.UTC()}
	var config []byte
	var firstSeen string
	err = transaction.QueryRowContext(ctx, `
SELECT fingerprint, display_name, protocol, canonical_config_encrypted, origin, origin_ref, first_seen_at
FROM nodes WHERE id = ?`, nodeID).Scan(&record.Fingerprint, &record.DisplayName, &record.Protocol,
		&config, &record.Origin, &record.OriginRef, &firstSeen)
	if errors.Is(err, sql.ErrNoRows) {
		return NodeTombstoneRecord{}, ErrNotFound
	}
	if err != nil {
		return NodeTombstoneRecord{}, fmt.Errorf("read node for tombstone: %w", err)
	}
	var listeners int
	if err := transaction.QueryRowContext(ctx, `SELECT COUNT(*) FROM listeners WHERE node_id = ?`, nodeID).Scan(&listeners); err != nil {
		return NodeTombstoneRecord{}, fmt.Errorf("count node listeners: %w", err)
	}
	if listeners > 0 {
		return NodeTombstoneRecord{}, ErrNodeReferenced
	}
	links, err := activeTombstoneLinks(ctx, transaction, nodeID)
	if err != nil {
		return NodeTombstoneRecord{}, err
	}
	linksJSON, err := json.Marshal(links)
	if err != nil {
		return NodeTombstoneRecord{}, fmt.Errorf("encode tombstone links: %w", err)
	}
	if _, err := transaction.ExecContext(ctx, `DELETE FROM node_tombstones WHERE fingerprint = ?`, record.Fingerprint); err != nil {
		return NodeTombstoneRecord{}, fmt.Errorf("replace node tombstone: %w", err)
	}
	if _, err := transaction.ExecContext(ctx, `
INSERT INTO node_tombstones(
    node_id, fingerprint, display_name, protocol, canonical_config_encrypted, origin, origin_ref,
    first_seen_at, links_json, reason, plan_id, source_result, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?)`,
		nodeID, record.Fingerprint, record.DisplayName, record.Protocol, config, record.Origin, record.OriginRef,
		firstSeen, string(linksJSON), reason, planID, record.CreatedAt.Format(time.RFC3339Nano)); err != nil {
		return NodeTombstoneRecord{}, fmt.Errorf("insert node tombstone: %w", err)
	}
	if _, err := transaction.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, nodeID); err != nil {
		return NodeTombstoneRecord{}, fmt.Errorf("delete tombstoned node: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return NodeTombstoneRecord{}, fmt.Errorf("commit node tombstone: %w", err)
	}
	return record, nil
}

func activeTombstoneLinks(ctx context.Context, transaction *sql.Tx, nodeID string) ([]tombstoneLink, error) {
	rows, err := transaction.QueryContext(ctx, `
SELECT sn.subscription_id, sn.snapshot_id, sn.source_name
FROM subscription_nodes sn
JOIN subscription_snapshots ss ON ss.id = sn.snapshot_id AND ss.status = 'active'
WHERE sn.node_id = ?
ORDER BY sn.subscription_id`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("read tombstone links: %w", err)
	}
	defer rows.Close()
	links := []tombstoneLink{}
	for rows.Next() {
		var link tombstoneLink
		if err := rows.Scan(&link.SubscriptionID, &link.SnapshotID, &link.SourceName); err != nil {
			return nil, fmt.Errorf("scan tombstone link: %w", err)
		}
		links = append(links, link)
	}
	return links, rows.Err()
}

// SetNodeTombstoneSourceResult records what the source-side delete did.
func (s *Store) SetNodeTombstoneSourceResult(ctx context.Context, nodeID, result string) error {
	if _, err := s.db.ExecContext(ctx, `UPDATE node_tombstones SET source_result = ? WHERE node_id = ?`, result, nodeID); err != nil {
		return fmt.Errorf("record tombstone source result: %w", err)
	}
	return nil
}

// ListNodeTombstones pages the tombstones, newest first.
func (s *Store) ListNodeTombstones(ctx context.Context, limit, offset int) ([]NodeTombstoneRecord, error) {
	if limit < 1 || limit > 1000 {
		limit = 200
	}
	offset = max(offset, 0)
	rows, err := s.db.QueryContext(ctx, `
SELECT node_id, fingerprint, display_name, protocol, origin, origin_ref, reason, plan_id, source_result, created_at
FROM node_tombstones ORDER BY created_at DESC, node_id ASC LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list node tombstones: %w", err)
	}
	defer rows.Close()
	records := []NodeTombstoneRecord{}
	for rows.Next() {
		var record NodeTombstoneRecord
		var created string
		if err := rows.Scan(&record.NodeID, &record.Fingerprint, &record.DisplayName, &record.Protocol, &record.Origin,
			&record.OriginRef, &record.Reason, &record.PlanID, &record.SourceResult, &created); err != nil {
			return nil, fmt.Errorf("scan node tombstone: %w", err)
		}
		record.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		records = append(records, record)
	}
	return records, rows.Err()
}

// RestoreNodeTombstone undoes a cleanup: the node comes back as a fresh
// candidate under its old id, linked again to the snapshots that listed it if
// they are still active. When a node with the fingerprint already exists (its
// source re-created it), only the tombstone is dropped and restored is false.
func (s *Store) RestoreNodeTombstone(ctx context.Context, nodeID string, now time.Time) (bool, error) {
	transaction, err := s.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return false, fmt.Errorf("begin node restore: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	var fingerprint, displayName, protocol, origin, originRef, firstSeen, linksJSON string
	var config []byte
	err = transaction.QueryRowContext(ctx, `
SELECT fingerprint, display_name, protocol, canonical_config_encrypted, origin, origin_ref, first_seen_at, links_json
FROM node_tombstones WHERE node_id = ?`, nodeID).Scan(&fingerprint, &displayName, &protocol, &config,
		&origin, &originRef, &firstSeen, &linksJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("read node tombstone: %w", err)
	}
	if _, err := transaction.ExecContext(ctx, `DELETE FROM node_tombstones WHERE node_id = ?`, nodeID); err != nil {
		return false, fmt.Errorf("drop node tombstone: %w", err)
	}
	var present int
	if err := transaction.QueryRowContext(ctx, `SELECT COUNT(*) FROM nodes WHERE id = ? OR fingerprint = ?`, nodeID, fingerprint).Scan(&present); err != nil {
		return false, fmt.Errorf("check restored node: %w", err)
	}
	restored := present == 0
	if restored {
		timestamp := now.UTC().Format(time.RFC3339Nano)
		if _, err := transaction.ExecContext(ctx, `
INSERT INTO nodes(
    id, fingerprint, display_name, protocol, canonical_config_encrypted,
    lifecycle_state, first_seen_at, last_seen_at, retired_at, version, origin, origin_ref
) VALUES (?, ?, ?, ?, ?, 'candidate', ?, ?, NULL, 1, ?, ?)`,
			nodeID, fingerprint, displayName, protocol, config, firstSeen, timestamp, origin, originRef); err != nil {
			return false, fmt.Errorf("restore node: %w", err)
		}
		var links []tombstoneLink
		if err := json.Unmarshal([]byte(linksJSON), &links); err != nil {
			return false, fmt.Errorf("decode tombstone links: %w", err)
		}
		for _, link := range links {
			if _, err := transaction.ExecContext(ctx, `
INSERT OR IGNORE INTO subscription_nodes(subscription_id, snapshot_id, node_id, source_name)
SELECT ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM subscription_snapshots WHERE id = ? AND status = 'active')`,
				link.SubscriptionID, link.SnapshotID, nodeID, link.SourceName, link.SnapshotID); err != nil {
				return false, fmt.Errorf("relink restored node: %w", err)
			}
		}
	}
	if err := transaction.Commit(); err != nil {
		return false, fmt.Errorf("commit node restore: %w", err)
	}
	return restored, nil
}

// nodeTombstoned reports whether a subscription refresh must skip this
// fingerprint because a confirmed cleanup deleted it.
func nodeTombstoned(ctx context.Context, transaction *sql.Tx, fingerprint string) (bool, error) {
	var count int
	if err := transaction.QueryRowContext(ctx, `SELECT COUNT(*) FROM node_tombstones WHERE fingerprint = ?`, fingerprint).Scan(&count); err != nil {
		return false, fmt.Errorf("check node tombstone: %w", err)
	}
	return count > 0, nil
}
