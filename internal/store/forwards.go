package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// PortForwardRecord is one SSH local port forward row (internal/portforward).
type PortForwardRecord struct {
	ID          string
	Name        string
	Target      string
	Identity    string
	LocalHost   string
	LocalPort   int
	RemoteHost  string
	RemotePort  int
	Enabled     bool
	Note        string
	AdoptedUnit string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

const portForwardColumns = `id, name, target, identity, local_host, local_port, remote_host, remote_port,
enabled, note, adopted_unit, created_at, updated_at`

func scanPortForward(scanner interface{ Scan(...any) error }) (PortForwardRecord, error) {
	var record PortForwardRecord
	var enabled int
	var created, updated string
	if err := scanner.Scan(&record.ID, &record.Name, &record.Target, &record.Identity, &record.LocalHost,
		&record.LocalPort, &record.RemoteHost, &record.RemotePort, &enabled, &record.Note, &record.AdoptedUnit,
		&created, &updated); err != nil {
		return PortForwardRecord{}, err
	}
	record.Enabled = enabled != 0
	record.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	record.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return record, nil
}

// ListPortForwards returns every forward ordered by local port, then id.
/*
端口映射由守护进程托管 ssh -N -L, 可接管 systemd 用户单元
.agents/notes/implemented/feature/2026-12-22-port-forwards-backend.md
*/
func (s *Store) ListPortForwards(ctx context.Context) ([]PortForwardRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+portForwardColumns+` FROM port_forwards ORDER BY local_port ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list port forwards: %w", err)
	}
	defer rows.Close()
	records := make([]PortForwardRecord, 0)
	for rows.Next() {
		record, err := scanPortForward(rows)
		if err != nil {
			return nil, fmt.Errorf("scan port forward: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate port forwards: %w", err)
	}
	return records, nil
}

// GetPortForward returns one forward or ErrNotFound.
func (s *Store) GetPortForward(ctx context.Context, id string) (PortForwardRecord, error) {
	record, err := scanPortForward(s.db.QueryRowContext(ctx, `SELECT `+portForwardColumns+` FROM port_forwards WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return PortForwardRecord{}, ErrNotFound
	}
	if err != nil {
		return PortForwardRecord{}, fmt.Errorf("get port forward: %w", err)
	}
	return record, nil
}

// CreatePortForward inserts a forward; a taken local address is ErrConflict.
func (s *Store) CreatePortForward(ctx context.Context, record PortForwardRecord) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO port_forwards(`+portForwardColumns+`)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		record.ID, record.Name, record.Target, record.Identity, record.LocalHost, record.LocalPort,
		record.RemoteHost, record.RemotePort, boolInt(record.Enabled), record.Note, record.AdoptedUnit,
		record.CreatedAt.UTC().Format(time.RFC3339Nano), record.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueConstraint(err) {
			return ErrConflict
		}
		return fmt.Errorf("create port forward: %w", err)
	}
	return nil
}

// UpdatePortForward replaces every column but id and created_at.
func (s *Store) UpdatePortForward(ctx context.Context, record PortForwardRecord) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE port_forwards SET name = ?, target = ?, identity = ?, local_host = ?, local_port = ?, remote_host = ?,
    remote_port = ?, enabled = ?, note = ?, adopted_unit = ?, updated_at = ?
WHERE id = ?`,
		record.Name, record.Target, record.Identity, record.LocalHost, record.LocalPort, record.RemoteHost,
		record.RemotePort, boolInt(record.Enabled), record.Note, record.AdoptedUnit,
		record.UpdatedAt.UTC().Format(time.RFC3339Nano), record.ID)
	if err != nil {
		if isUniqueConstraint(err) {
			return ErrConflict
		}
		return fmt.Errorf("update port forward: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeletePortForward removes a forward; a missing one is ErrNotFound.
func (s *Store) DeletePortForward(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM port_forwards WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete port forward: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}
