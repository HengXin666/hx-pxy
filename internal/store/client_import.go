package store

import (
	"context"
	"fmt"
	"time"
)

// ClientImport is the client layer state `hx-pxyd adopt` writes into a data
// directory: profiles (URLs already sealed with this store's master key),
// enhancement layers, remembered selections and the client settings
// document. See docs/CLIENT_UNIFY.md §5.
type ClientImport struct {
	Profiles     []ClientProfileRecord
	Enhancements []ClientEnhancementRecord
	Selections   []ClientSelectionRecord
	// SettingsKey and Settings set one metadata row; empty Settings leaves
	// the stored document alone.
	SettingsKey string
	Settings    string
}

// ImportClientState upserts everything in one transaction: the import lands
// whole or not at all. Rows are matched by their keys (profile id; scope and
// kind; profile and group), so importing the same state twice changes
// nothing the second time.
func (s *Store) ImportClientState(ctx context.Context, state ClientImport) error {
	transaction, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin client import: %w", err)
	}
	defer func() { _ = transaction.Rollback() }()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, record := range state.Profiles {
		var vergeUID any
		if record.VergeUID != "" {
			vergeUID = record.VergeUID
		}
		if _, err := transaction.ExecContext(ctx, `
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
			record.CreatedAt.UTC().Format(time.RFC3339Nano), record.UpdatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
			if isUniqueConstraint(err) {
				return fmt.Errorf("import client profile %s: %w", record.ID, ErrConflict)
			}
			return fmt.Errorf("import client profile %s: %w", record.ID, err)
		}
	}
	for _, record := range state.Enhancements {
		if _, err := transaction.ExecContext(ctx, `
INSERT INTO client_enhancements(scope, kind, content, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(scope, kind) DO UPDATE SET content = excluded.content, updated_at = excluded.updated_at`,
			record.Scope, record.Kind, record.Content, record.UpdatedAt.UTC().Format(time.RFC3339Nano)); err != nil {
			return fmt.Errorf("import client enhancement %s/%s: %w", record.Scope, record.Kind, err)
		}
	}
	for _, record := range state.Selections {
		if _, err := transaction.ExecContext(ctx, `
INSERT INTO client_selections(profile_id, group_name, now, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT(profile_id, group_name) DO UPDATE SET now = excluded.now, updated_at = excluded.updated_at`,
			record.ProfileID, record.GroupName, record.Now, now); err != nil {
			return fmt.Errorf("import client selection %s/%s: %w", record.ProfileID, record.GroupName, err)
		}
	}
	if state.Settings != "" {
		if state.SettingsKey == "" {
			return fmt.Errorf("import client settings: metadata key is required")
		}
		if _, err := transaction.ExecContext(ctx, `
INSERT INTO system_metadata(key, value, updated_at) VALUES (?, ?, ?)
ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
			state.SettingsKey, state.Settings, now); err != nil {
			return fmt.Errorf("import client settings: %w", err)
		}
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("commit client import: %w", err)
	}
	return nil
}
