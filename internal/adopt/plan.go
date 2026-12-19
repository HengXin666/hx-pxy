package adopt

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// Action is what adopt did (or would do) with one item.
type Action string

const (
	Create    Action = "create"
	Update    Action = "update"
	Unchanged Action = "unchanged"
	Conflict  Action = "conflict"
	Absent    Action = "absent"
)

// ProfileResult is one source profile's outcome.
type ProfileResult struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Action Action `json:"action"`
	Reason string `json:"reason,omitempty"`
}

// Counts tallies rows by action.
type Counts struct {
	Create    int `json:"create"`
	Update    int `json:"update"`
	Unchanged int `json:"unchanged"`
}

func (c *Counts) add(action Action) {
	switch action {
	case Create:
		c.Create++
	case Update:
		c.Update++
	default:
		c.Unchanged++
	}
}

// Report is the outcome of one run.
type Report struct {
	DryRun        bool            `json:"dry_run"`
	Profiles      []ProfileResult `json:"profiles"`
	Enhancements  Counts          `json:"enhancements"`
	Selections    Counts          `json:"selections"`
	Settings      Action          `json:"settings"`
	ActiveProfile string          `json:"active_profile,omitempty"`
	GeoData       []string        `json:"geo_data,omitempty"`
}

// sourceState is everything adopt reads from the source database.
type sourceState struct {
	profiles     []store.ClientProfileRecord
	enhancements map[string][]store.ClientEnhancementRecord // by scope
	selections   map[string][]store.ClientSelectionRecord   // by profile id
	settings     string                                     // raw document, empty when unset
}

func (s sourceState) hasSealedURLs() bool {
	for _, profile := range s.profiles {
		if len(profile.URLEncrypted) > 0 {
			return true
		}
	}
	return false
}

func readState(ctx context.Context, source *store.Store) (sourceState, error) {
	state := sourceState{
		enhancements: map[string][]store.ClientEnhancementRecord{},
		selections:   map[string][]store.ClientSelectionRecord{},
	}
	var err error
	if state.profiles, err = source.ListClientProfiles(ctx); err != nil {
		return state, err
	}
	scopes := []string{clientprofile.ScopeGlobal}
	for _, profile := range state.profiles {
		scopes = append(scopes, profile.ID)
		if state.selections[profile.ID], err = source.ListClientSelections(ctx, profile.ID); err != nil {
			return state, err
		}
	}
	for _, scope := range scopes {
		if state.enhancements[scope], err = source.ListClientEnhancements(ctx, scope); err != nil {
			return state, err
		}
	}
	state.settings, err = source.GetMetadata(ctx, clientprofile.SettingsMetadataKey)
	if errors.Is(err, store.ErrNotFound) {
		state.settings, err = "", nil
	}
	return state, err
}

type planResult struct{ store.ClientImport }

func (p planResult) changes() bool {
	return len(p.Profiles)+len(p.Enhancements)+len(p.Selections) > 0 || p.Settings != ""
}

func urlAD(id string) []byte { return []byte("client-profile-url:" + id) }

// plan compares the source state with the target and returns the rows to
// write; every row it returns differs from the target.
func plan(ctx context.Context, state sourceState, target *store.Store, sourceKey, targetKey *secret.Box, report *Report) (planResult, error) {
	var result planResult
	existing, err := target.ListClientProfiles(ctx)
	if err != nil {
		return result, err
	}
	byID := make(map[string]store.ClientProfileRecord, len(existing))
	byVerge := make(map[string]string, len(existing))
	for _, record := range existing {
		byID[record.ID] = record
		if record.VergeUID != "" {
			byVerge[record.VergeUID] = record.ID
		}
	}
	imported := map[string]bool{}
	for _, profile := range state.profiles {
		outcome := ProfileResult{ID: profile.ID, Name: profile.Name}
		if owner, taken := byVerge[profile.VergeUID]; profile.VergeUID != "" && taken && owner != profile.ID {
			outcome.Action, outcome.Reason = Conflict, fmt.Sprintf("target profile %s already holds Verge uid %s", owner, profile.VergeUID)
			report.Profiles = append(report.Profiles, outcome)
			continue
		}
		plainURL, err := openURL(sourceKey, profile)
		if err != nil {
			return result, fmt.Errorf("open source profile %s URL: %w", profile.ID, err)
		}
		current, exists := byID[profile.ID]
		outcome.Action = Create
		if exists {
			currentURL, err := openURL(targetKey, current)
			if err == nil && sameProfile(profile, plainURL, current, currentURL) {
				outcome.Action = Unchanged
			} else {
				outcome.Action = Update
			}
		}
		imported[profile.ID] = true
		report.Profiles = append(report.Profiles, outcome)
		if outcome.Action == Unchanged {
			continue
		}
		record := profile
		record.URLEncrypted = nil
		if plainURL != nil {
			if record.URLEncrypted, err = targetKey.Seal(plainURL, urlAD(profile.ID)); err != nil {
				return result, fmt.Errorf("seal profile %s URL: %w", profile.ID, err)
			}
		}
		result.Profiles = append(result.Profiles, record)
	}
	for scope, layers := range state.enhancements {
		if scope != clientprofile.ScopeGlobal && !imported[scope] {
			continue
		}
		current, err := target.ListClientEnhancements(ctx, scope)
		if err != nil {
			return result, err
		}
		have := map[string]string{}
		for _, layer := range current {
			have[layer.Kind] = layer.Content
		}
		for _, layer := range layers {
			content, exists := have[layer.Kind]
			action := actionFor(exists, content == layer.Content)
			report.Enhancements.add(action)
			if action != Unchanged {
				result.Enhancements = append(result.Enhancements, layer)
			}
		}
	}
	for profileID, selections := range state.selections {
		if !imported[profileID] {
			continue
		}
		current, err := target.ListClientSelections(ctx, profileID)
		if err != nil {
			return result, err
		}
		have := map[string]string{}
		for _, selection := range current {
			have[selection.GroupName] = selection.Now
		}
		for _, selection := range selections {
			now, exists := have[selection.GroupName]
			action := actionFor(exists, now == selection.Now)
			report.Selections.add(action)
			if action != Unchanged {
				result.Selections = append(result.Selections, selection)
			}
		}
	}
	return result, planSettings(ctx, state, target, imported, &result, report)
}

func planSettings(ctx context.Context, state sourceState, target *store.Store, imported map[string]bool, result *planResult, report *Report) error {
	report.Settings = Absent
	if state.settings == "" {
		return nil
	}
	settings := clientprofile.DefaultSettings()
	if err := json.Unmarshal([]byte(state.settings), &settings); err != nil {
		return fmt.Errorf("decode source client settings: %w", err)
	}
	if settings.ActiveProfile != "" && !imported[settings.ActiveProfile] {
		// The active profile did not come along; start with none active.
		settings.ActiveProfile = ""
	}
	report.ActiveProfile = settings.ActiveProfile
	encoded, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	current, err := target.GetMetadata(ctx, clientprofile.SettingsMetadataKey)
	exists := err == nil
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return err
	}
	report.Settings = actionFor(exists, exists && sameJSON(current, encoded))
	if report.Settings != Unchanged {
		result.SettingsKey = clientprofile.SettingsMetadataKey
		result.Settings = string(encoded)
	}
	return nil
}

func actionFor(exists, same bool) Action {
	switch {
	case !exists:
		return Create
	case same:
		return Unchanged
	default:
		return Update
	}
}

func openURL(key *secret.Box, record store.ClientProfileRecord) ([]byte, error) {
	if len(record.URLEncrypted) == 0 {
		return nil, nil
	}
	if key == nil {
		return nil, errors.New("no master key")
	}
	return key.Open(record.URLEncrypted, urlAD(record.ID))
}

// sameProfile compares what the user set; usage and the last fetch error are
// refreshed state and follow the source on any other change.
func sameProfile(source store.ClientProfileRecord, sourceURL []byte, target store.ClientProfileRecord, targetURL []byte) bool {
	return source.Name == target.Name && source.Type == target.Type && bytes.Equal(sourceURL, targetURL) &&
		bytes.Equal(source.Content, target.Content) && source.AutoUpdateMinutes == target.AutoUpdateMinutes &&
		source.VergeUID == target.VergeUID && source.Position == target.Position
}

func sameJSON(current string, encoded []byte) bool {
	var left, right any
	if json.Unmarshal([]byte(current), &left) != nil || json.Unmarshal(encoded, &right) != nil {
		return false
	}
	a, _ := json.Marshal(left)
	b, _ := json.Marshal(right)
	return bytes.Equal(a, b)
}
