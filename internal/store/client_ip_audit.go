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
// JSON the caller wrote; List leaves it empty
type ClientIPAuditRecord struct {
	Node      string
	ExitIP    string
	Type      string
	Grade     string
	Score     int
	Tags      []string
	Country   string // located country, ISO alpha-2
	Origin    string // native | broadcast | unknown
	Report    string
	CheckedAt time.Time
}

const upsertClientIPAudit = `
INSERT INTO client_ip_audits(node, exit_ip, ip_type, grade, score, tags, country, origin, report, checked_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(node) DO UPDATE SET exit_ip = excluded.exit_ip, ip_type = excluded.ip_type, grade = excluded.grade,
    score = excluded.score, tags = excluded.tags, country = excluded.country, origin = excluded.origin,
    report = excluded.report, checked_at = excluded.checked_at`

// PutClientIPAudit stores or replaces the report of one node
/*
出口 IP 验货单按节点落库, 列表只读摘要列
.agents/notes/implemented/feature/2026-12-29-ip-quality.md
*/
func (s *Store) PutClientIPAudit(ctx context.Context, record ClientIPAuditRecord) error {
	tags, err := json.Marshal(record.Tags)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, upsertClientIPAudit,
		record.Node, record.ExitIP, record.Type, record.Grade, record.Score, string(tags), record.Country, record.Origin,
		record.Report, record.CheckedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("put ip audit %q: %w", record.Node, err)
	}
	return nil
}

// ListClientIPAudits lists every node's summary, by node name
func (s *Store) ListClientIPAudits(ctx context.Context) ([]ClientIPAuditRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
SELECT node, exit_ip, ip_type, grade, score, tags, country, origin, checked_at FROM client_ip_audits ORDER BY node`)
	if err != nil {
		return nil, fmt.Errorf("list ip audits: %w", err)
	}
	defer rows.Close()
	records := []ClientIPAuditRecord{}
	for rows.Next() {
		var record ClientIPAuditRecord
		var tags, checked string
		if err := rows.Scan(&record.Node, &record.ExitIP, &record.Type, &record.Grade, &record.Score, &tags,
			&record.Country, &record.Origin, &checked); err != nil {
			return nil, fmt.Errorf("scan ip audit: %w", err)
		}
		_ = json.Unmarshal([]byte(tags), &record.Tags)
		record.CheckedAt, _ = time.Parse(time.RFC3339Nano, checked)
		records = append(records, record)
	}
	return records, rows.Err()
}

// GetClientIPAudit reads one node's full report: its own, or its exit's
func (s *Store) GetClientIPAudit(ctx context.Context, node string) (ClientIPAuditRecord, error) {
	var record ClientIPAuditRecord
	var tags, checked string
	err := s.db.QueryRowContext(ctx, `
SELECT a.node, a.exit_ip, a.ip_type, a.grade, a.score, a.tags, a.country, a.origin,
    CASE WHEN a.report != '' THEN a.report ELSE COALESCE(e.report, '') END, a.checked_at
FROM client_ip_audits a LEFT JOIN client_ip_exits e ON e.exit_ip = a.exit_ip WHERE a.node = ?`, node).
		Scan(&record.Node, &record.ExitIP, &record.Type, &record.Grade, &record.Score, &tags, &record.Country, &record.Origin,
			&record.Report, &checked)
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

// ClientIPExitRecord is the full report of one exit IP
type ClientIPExitRecord struct {
	ExitIP    string
	Report    string
	CheckedAt time.Time
}

// PutClientIPExit stores or replaces the report of one exit
/*
自动 IP 质量分类: 报告按出口落库, 共用出口的节点只留摘要
.agents/notes/implemented/feature/2026-12-30-ip-auto-class.md
*/
func (s *Store) PutClientIPExit(ctx context.Context, record ClientIPExitRecord) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO client_ip_exits(exit_ip, report, checked_at) VALUES (?, ?, ?)
ON CONFLICT(exit_ip) DO UPDATE SET report = excluded.report, checked_at = excluded.checked_at`,
		record.ExitIP, record.Report, record.CheckedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("put ip exit %q: %w", record.ExitIP, err)
	}
	return nil
}

// GetClientIPExit reads one exit's report
func (s *Store) GetClientIPExit(ctx context.Context, exitIP string) (ClientIPExitRecord, error) {
	record := ClientIPExitRecord{ExitIP: exitIP}
	var checked string
	err := s.db.QueryRowContext(ctx, `SELECT report, checked_at FROM client_ip_exits WHERE exit_ip = ?`, exitIP).
		Scan(&record.Report, &checked)
	if errors.Is(err, sql.ErrNoRows) {
		return ClientIPExitRecord{}, ErrNotFound
	}
	if err != nil {
		return ClientIPExitRecord{}, fmt.Errorf("get ip exit %q: %w", exitIP, err)
	}
	record.CheckedAt, _ = time.Parse(time.RFC3339Nano, checked)
	return record, nil
}

// PutClientIPAudits stores many node summaries in one transaction
func (s *Store) PutClientIPAudits(ctx context.Context, records []ClientIPAuditRecord) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	statement, err := tx.PrepareContext(ctx, upsertClientIPAudit)
	if err != nil {
		return err
	}
	defer statement.Close()
	for _, record := range records {
		tags, err := json.Marshal(record.Tags)
		if err != nil {
			return err
		}
		if _, err := statement.ExecContext(ctx, record.Node, record.ExitIP, record.Type, record.Grade, record.Score,
			string(tags), record.Country, record.Origin, record.Report, record.CheckedAt.UTC().Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("put ip audit %q: %w", record.Node, err)
		}
	}
	return tx.Commit()
}
