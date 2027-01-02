package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// ClientProfileRecord is one desktop Clash profile row. URLEncrypted is
// sealed by the caller; the store never sees the plain subscription URL.
type ClientProfileRecord struct {
	ID                string
	Name              string
	Type              string
	URLEncrypted      []byte
	Content           []byte
	AutoUpdateMinutes int
	UsageJSON         string
	LastError         string
	VergeUID          string
	Position          int
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// ClientEnhancementRecord is one enhancement layer text.
type ClientEnhancementRecord struct {
	Scope     string
	Kind      string
	Content   string
	UpdatedAt time.Time
}

// ClientSelectionRecord is the member a group of one profile last selected.
type ClientSelectionRecord struct {
	ProfileID string
	GroupName string
	Now       string
}

const clientProfileColumns = `id, name, type, url_encrypted, content, auto_update_minutes, usage_json,
last_error, COALESCE(verge_uid, ''), position, created_at, updated_at`

/*
客户端形态后端: Clash profile 合并进 hx-pxy 自己的数据面文档
.agents/notes/implemented/architecture/2026-12-19-client-profile-backend.md
*/
func scanClientProfile(scanner interface{ Scan(...any) error }) (ClientProfileRecord, error) {
	var record ClientProfileRecord
	var created, updated string
	if err := scanner.Scan(&record.ID, &record.Name, &record.Type, &record.URLEncrypted, &record.Content,
		&record.AutoUpdateMinutes, &record.UsageJSON, &record.LastError, &record.VergeUID, &record.Position,
		&created, &updated); err != nil {
		return ClientProfileRecord{}, err
	}
	record.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	record.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	return record, nil
}

// ListClientProfiles returns every profile by position, then id.
func (s *Store) ListClientProfiles(ctx context.Context) ([]ClientProfileRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+clientProfileColumns+` FROM client_profiles ORDER BY position ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list client profiles: %w", err)
	}
	defer rows.Close()
	records := make([]ClientProfileRecord, 0)
	for rows.Next() {
		record, err := scanClientProfile(rows)
		if err != nil {
			return nil, fmt.Errorf("scan client profile: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate client profiles: %w", err)
	}
	return records, nil
}

// GetClientProfile returns one profile or ErrNotFound.
func (s *Store) GetClientProfile(ctx context.Context, id string) (ClientProfileRecord, error) {
	record, err := scanClientProfile(s.db.QueryRowContext(ctx, `SELECT `+clientProfileColumns+` FROM client_profiles WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return ClientProfileRecord{}, ErrNotFound
	}
	if err != nil {
		return ClientProfileRecord{}, fmt.Errorf("get client profile: %w", err)
	}
	return record, nil
}

// GetClientProfileByVergeUID finds the profile an earlier Verge import made.
func (s *Store) GetClientProfileByVergeUID(ctx context.Context, uid string) (ClientProfileRecord, error) {
	record, err := scanClientProfile(s.db.QueryRowContext(ctx, `SELECT `+clientProfileColumns+` FROM client_profiles WHERE verge_uid = ?`, uid))
	if errors.Is(err, sql.ErrNoRows) {
		return ClientProfileRecord{}, ErrNotFound
	}
	if err != nil {
		return ClientProfileRecord{}, fmt.Errorf("get client profile by verge uid: %w", err)
	}
	return record, nil
}

// PutClientProfile inserts or replaces one profile row by id.
func (s *Store) PutClientProfile(ctx context.Context, record ClientProfileRecord) error {
	var vergeUID any
	if record.VergeUID != "" {
		vergeUID = record.VergeUID
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO client_profiles(id, name, type, url_encrypted, content, auto_update_minutes, usage_json,
    last_error, verge_uid, position, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
    name = excluded.name, type = excluded.type, url_encrypted = excluded.url_encrypted,
    content = excluded.content, auto_update_minutes = excluded.auto_update_minutes,
    usage_json = excluded.usage_json, last_error = excluded.last_error, verge_uid = excluded.verge_uid,
    position = excluded.position, updated_at = excluded.updated_at`,
		record.ID, record.Name, record.Type, record.URLEncrypted, record.Content, record.AutoUpdateMinutes,
		record.UsageJSON, record.LastError, vergeUID, record.Position,
		record.CreatedAt.UTC().Format(time.RFC3339Nano), record.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		if isUniqueConstraint(err) {
			return ErrConflict
		}
		return fmt.Errorf("put client profile: %w", err)
	}
	return nil
}

// DeleteClientProfile removes a profile, its layers and its selections.
func (s *Store) DeleteClientProfile(ctx context.Context, id string) error {
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete client profile: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	result, err := transaction.ExecContext(ctx, `DELETE FROM client_profiles WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete client profile: %w", err)
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return ErrNotFound
	}
	if _, err := transaction.ExecContext(ctx, `DELETE FROM client_enhancements WHERE scope = ?`, id); err != nil {
		return fmt.Errorf("delete client profile layers: %w", err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit delete client profile: %w", err)
	}
	return nil
}

// ListClientEnhancements returns every layer of one scope.
func (s *Store) ListClientEnhancements(ctx context.Context, scope string) ([]ClientEnhancementRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT scope, kind, content, updated_at FROM client_enhancements WHERE scope = ? ORDER BY kind`, scope)
	if err != nil {
		return nil, fmt.Errorf("list client enhancements: %w", err)
	}
	defer rows.Close()
	records := make([]ClientEnhancementRecord, 0)
	for rows.Next() {
		var record ClientEnhancementRecord
		var updated string
		if err := rows.Scan(&record.Scope, &record.Kind, &record.Content, &updated); err != nil {
			return nil, fmt.Errorf("scan client enhancement: %w", err)
		}
		record.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate client enhancements: %w", err)
	}
	return records, nil
}

// PutClientEnhancement stores a layer; empty content removes it.
func (s *Store) PutClientEnhancement(ctx context.Context, record ClientEnhancementRecord) error {
	if record.Content == "" {
		if _, err := s.db.ExecContext(ctx, `DELETE FROM client_enhancements WHERE scope = ? AND kind = ?`, record.Scope, record.Kind); err != nil {
			return fmt.Errorf("delete client enhancement: %w", err)
		}
		return nil
	}
	_, err := s.db.ExecContext(ctx, `
INSERT INTO client_enhancements(scope, kind, content, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(scope, kind) DO UPDATE SET content = excluded.content, updated_at = excluded.updated_at`,
		record.Scope, record.Kind, record.Content, record.UpdatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("put client enhancement: %w", err)
	}
	return nil
}

// ListClientSelections returns every remembered selection of one profile.
func (s *Store) ListClientSelections(ctx context.Context, profileID string) ([]ClientSelectionRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT profile_id, group_name, now FROM client_selections WHERE profile_id = ? ORDER BY group_name`, profileID)
	if err != nil {
		return nil, fmt.Errorf("list client selections: %w", err)
	}
	defer rows.Close()
	records := make([]ClientSelectionRecord, 0)
	for rows.Next() {
		var record ClientSelectionRecord
		if err := rows.Scan(&record.ProfileID, &record.GroupName, &record.Now); err != nil {
			return nil, fmt.Errorf("scan client selection: %w", err)
		}
		records = append(records, record)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate client selections: %w", err)
	}
	return records, nil
}

// DeleteClientSelection forgets the member a group selected; one never
// remembered is no error. The smart selection's unpin uses it (#254).
/*
智能选配: 每个用途 × 地区槽按延迟, 网速, 纯净档打分, 连续两轮好 20% 才换, 手选钉住
.agents/notes/implemented/feature/2027-01-02-smart-pick.md
*/
func (s *Store) DeleteClientSelection(ctx context.Context, profileID, groupName string) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM client_selections WHERE profile_id = ? AND group_name = ?`, profileID, groupName); err != nil {
		return fmt.Errorf("delete client selection: %w", err)
	}
	return nil
}

// PutClientSelection remembers the member a group selected.
func (s *Store) PutClientSelection(ctx context.Context, record ClientSelectionRecord) error {
	_, err := s.db.ExecContext(ctx, `
INSERT INTO client_selections(profile_id, group_name, now, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(profile_id, group_name) DO UPDATE SET now = excluded.now, updated_at = excluded.updated_at`,
		record.ProfileID, record.GroupName, record.Now, time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("put client selection: %w", err)
	}
	return nil
}
