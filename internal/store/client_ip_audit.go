package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ClientIPAuditRecord is the stored 验货单 of one node. Report is the full
// JSON the caller wrote; List leaves it empty.
type ClientIPAuditRecord struct {
	Node      string
	ExitIP    string
	Type      string
	Grade     string
	Score     int
	Tags      []string
	Report    string
	CheckedAt time.Time
}

// PutClientIPAudit stores or replaces the report of one node.
/*
出口 IP 验货单按节点落库, 列表只读摘要列
.agents/notes/implemented/feature/2026-12-29-ip-quality.md
*/
func (s *Store) PutClientIPAudit(ctx context.Context, record ClientIPAuditRecord) error {
	tags, err := json.Marshal(record.Tags)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO client_ip_audits(node, exit_ip, ip_type, grade, score, tags, report, checked_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(node) DO UPDATE SET exit_ip = excluded.exit_ip, ip_type = excluded.ip_type, grade = excluded.grade,
    score = excluded.score, tags = excluded.tags, report = excluded.report, checked_at = excluded.checked_at`,
		record.Node, record.ExitIP, record.Type, record.Grade, record.Score, string(tags), record.Report,
		record.CheckedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("put ip audit %q: %w", record.Node, err)
	}
	return nil
}

// ListClientIPAudits lists every node's summary, by node name.
func (s *Store) ListClientIPAudits(ctx context.Context) ([]ClientIPAuditRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT node, exit_ip, ip_type, grade, score, tags, checked_at FROM client_ip_audits ORDER BY node`)
	if err != nil {
		return nil, fmt.Errorf("list ip audits: %w", err)
	}
	defer rows.Close()
	records := []ClientIPAuditRecord{}
	for rows.Next() {
		var record ClientIPAuditRecord
		var tags, checked string
		if err := rows.Scan(&record.Node, &record.ExitIP, &record.Type, &record.Grade, &record.Score, &tags, &checked); err != nil {
			return nil, fmt.Errorf("scan ip audit: %w", err)
		}
		_ = json.Unmarshal([]byte(tags), &record.Tags)
		record.CheckedAt, _ = time.Parse(time.RFC3339Nano, checked)
		records = append(records, record)
	}
	return records, rows.Err()
}

// GetClientIPAudit reads one node's full report.
func (s *Store) GetClientIPAudit(ctx context.Context, node string) (ClientIPAuditRecord, error) {
	var record ClientIPAuditRecord
	var tags, checked string
	err := s.db.QueryRowContext(ctx, `
SELECT node, exit_ip, ip_type, grade, score, tags, report, checked_at FROM client_ip_audits WHERE node = ?`, node).
		Scan(&record.Node, &record.ExitIP, &record.Type, &record.Grade, &record.Score, &tags, &record.Report, &checked)
	if errors.Is(err, sql.ErrNoRows) {
		return ClientIPAuditRecord{}, ErrNotFound
	}
	if err != nil {
		return ClientIPAuditRecord{}, fmt.Errorf("get ip audit %q: %w", node, err)
	}
	_ = json.Unmarshal([]byte(tags), &record.Tags)
	record.CheckedAt, _ = time.Parse(time.RFC3339Nano, checked)
	return record, nil
}
