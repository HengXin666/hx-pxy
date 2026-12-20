package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// RemoteRecord is one registered remote hx-pxyd. APIKeySealed is sealed by
// internal/remote; the store never sees the plain API key.
type RemoteRecord struct {
	ID           string
	Name         string
	Transport    string
	URL          string
	SSHJSON      string
	APIKeySealed []byte
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

const remoteColumns = `id, name, transport, url, ssh_json, api_key_sealed, created_at, updated_at`

/*
远程服务器: 本机守护进程登记远程 hx-pxyd 并透传管理 API
.agents/notes/implemented/feature/2026-12-20-remote-servers.md
*/
func scanRemote(scanner interface{ Scan(...any) error }) (RemoteRecord, error) {
	var record RemoteRecord
	var created, updated string
	if err := scanner.Scan(&record.ID, &record.Name, &record.Transport, &record.URL, &record.SSHJSON,
		&record.APIKeySealed, &created, &updated); err != nil {
		return RemoteRecord{}, err
	}
	record.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	record.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return record, nil
}

// ListRemotes returns every remote ordered by name.
func (s *Store) ListRemotes(ctx context.Context) ([]RemoteRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+remoteColumns+` FROM remotes ORDER BY name ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list remotes: %w", err)
	}
	defer rows.Close()
	records := make([]RemoteRecord, 0)
	for rows.Next() {
		record, err := scanRemote(rows)
		if err != nil {
			return nil, fmt.Errorf("scan remote: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate remotes: %w", err)
	}
	return records, nil
}

// GetRemote returns one remote or ErrNotFound.
func (s *Store) GetRemote(ctx context.Context, id string) (RemoteRecord, error) {
	record, err := scanRemote(s.db.QueryRowContext(ctx, `SELECT `+remoteColumns+` FROM remotes WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return RemoteRecord{}, ErrNotFound
	}
	if err != nil {
		return RemoteRecord{}, fmt.Errorf("get remote: %w", err)
	}
	return record, nil
}

// CreateRemote inserts a remote; a taken name is ErrConflict.
func (s *Store) CreateRemote(ctx context.Context, record RemoteRecord) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO remotes(`+remoteColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		record.ID, record.Name, record.Transport, record.URL, record.SSHJSON, record.APIKeySealed,
		record.CreatedAt.UTC().Format(time.RFC3339Nano), record.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueConstraint(err) {
			return ErrConflict
		}
		return fmt.Errorf("create remote: %w", err)
	}
	return nil
}

// UpdateRemote replaces every column but id and created_at.
func (s *Store) UpdateRemote(ctx context.Context, record RemoteRecord) error {
	result, err := s.db.ExecContext(ctx, `
UPDATE remotes SET name = ?, transport = ?, url = ?, ssh_json = ?, api_key_sealed = ?, updated_at = ?
WHERE id = ?`,
		record.Name, record.Transport, record.URL, record.SSHJSON, record.APIKeySealed,
		record.UpdatedAt.UTC().Format(time.RFC3339Nano), record.ID)
	if err != nil {
		if isUniqueConstraint(err) {
			return ErrConflict
		}
		return fmt.Errorf("update remote: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeleteRemote removes a remote; a missing one is ErrNotFound.
func (s *Store) DeleteRemote(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM remotes WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete remote: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	return nil
}
