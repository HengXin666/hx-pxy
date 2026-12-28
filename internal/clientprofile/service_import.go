package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// ImportResult is the answer of POST /import/verge.
type ImportResult struct {
	Profiles     int      `json:"profiles"`
	Enhancements int      `json:"enhancements"`
	Active       string   `json:"active"`
	Skipped      []string `json:"skipped"`
}

// ImportVerge imports a Clash Verge Rev directory. Profiles are matched by
// Verge uid, so importing twice updates instead of duplicating. Profiles,
// layers and selections are stored first; the switch to the imported active
// profile, ports and TUN then goes through the normal validate-and-apply
// path, and a document that cannot apply leaves the previous state active
// and says so in skipped.
func (s *Service) ImportVerge(ctx context.Context, directory string, expected *uint64) (ImportResult, error) {
	directory, err := vergeDirectory(directory)
	if err != nil {
		return ImportResult{}, err
	}
	parsed, err := ParseVergeDirectory(directory)
	if err != nil {
		return ImportResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return ImportResult{}, err
	}
	result := ImportResult{Skipped: append([]string{}, parsed.Skipped...)}
	// Seed Verge's geo databases first, so validating the imported profile
	// does not depend on downloading them.
	if _, err := seedGeoData(directory, s.geoDataDirectory); err != nil {
		result.Skipped = append(result.Skipped, "geodata: "+err.Error())
	}
	existing, err := s.profiles(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	idByUID := make(map[string]string, len(parsed.Profiles))
	for index, imported := range parsed.Profiles {
		id, err := s.storeImportedProfile(ctx, imported, len(existing)+index)
		if err != nil {
			return ImportResult{}, err
		}
		idByUID[imported.UID] = id
		result.Profiles++
		for _, kind := range LayerOrder {
			if err := s.putLayer(ctx, id, kind, imported.Layers[kind]); err != nil {
				return ImportResult{}, err
			}
			if strings.TrimSpace(imported.Layers[kind]) != "" {
				result.Enhancements++
			}
		}
		for _, selection := range imported.Selected {
			if err := s.repository.PutClientSelection(ctx, store.ClientSelectionRecord{
				ProfileID: id, GroupName: selection.Group, Now: selection.Now,
			}); err != nil {
				return ImportResult{}, err
			}
		}
	}
	for _, kind := range GlobalLayerOrder {
		content, present := parsed.Global[kind]
		if !present {
			continue
		}
		if err := s.putLayer(ctx, ScopeGlobal, kind, content); err != nil {
			return ImportResult{}, err
		}
		if strings.TrimSpace(content) != "" {
			result.Enhancements++
		}
	}
	s.bump()

	current, err := s.loadCandidate(ctx)
	if err != nil {
		return ImportResult{}, err
	}
	next := current
	if id, ok := idByUID[parsed.Current]; ok {
		next.settings.ActiveProfile = id
		profile, err := s.profile(ctx, id)
		if err != nil {
			return ImportResult{}, err
		}
		next.profile = &profile
		if next.profileLayers, err = s.layers(ctx, id); err != nil {
			return ImportResult{}, err
		}
	} else if parsed.Current != "" {
		result.Skipped = append(result.Skipped, fmt.Sprintf("active profile %s was not imported", parsed.Current))
	}
	if parsed.Ports != nil {
		next.settings.Ports = *parsed.Ports
	}
	if parsed.TUN != nil {
		wantTUN := *parsed.TUN
		if wantTUN && s.dataplane != nil {
			if availability := s.dataplane.TUNAvailability(ctx); !availability.Available {
				result.Skipped = append(result.Skipped, "tun: "+availability.Reason)
				wantTUN = false
			}
		}
		next.settings.TUN = wantTUN
	}
	err = s.commit(ctx, next, true,
		func(ctx context.Context) error { return s.saveSettings(ctx, next.settings) },
		func(ctx context.Context) error { return s.saveSettings(ctx, current.settings) })
	if err != nil {
		var compileErr *CompileError
		if !errors.As(err, &compileErr) {
			return ImportResult{}, err
		}
		result.Skipped = append(result.Skipped, "activate: "+compileErr.Error())
		result.Active = current.settings.ActiveProfile
		return result, nil
	}
	result.Active = next.settings.ActiveProfile
	if parsed.SystemProxy != nil && s.systemProxy != nil {
		if err := s.setSystemProxyLocked(ctx, *parsed.SystemProxy); err != nil {
			result.Skipped = append(result.Skipped, "system proxy: "+err.Error())
		}
	}
	return result, nil
}

func (s *Service) storeImportedProfile(ctx context.Context, imported VergeProfile, position int) (string, error) {
	profile := Profile{
		ID: newProfileID(), Name: imported.Name, Type: imported.Type, URL: imported.URL, Content: imported.Content,
		AutoUpdateMinutes: imported.AutoUpdateMinutes, UpdatedAt: imported.UpdatedAt, Usage: imported.Usage,
		VergeUID: imported.UID, Position: position,
	}
	if profile.UpdatedAt.IsZero() {
		profile.UpdatedAt = s.now().UTC()
	}
	record, err := s.repository.GetClientProfileByVergeUID(ctx, imported.UID)
	switch {
	case err == nil:
		profile.ID, profile.Position = record.ID, record.Position
	case !errors.Is(err, store.ErrNotFound):
		return "", err
	}
	if profile.Type == ProfileRemote && profile.URL == "" {
		profile.Type = ProfileLocal
	}
	if err := s.putProfile(ctx, profile); err != nil {
		return "", err
	}
	return profile.ID, nil
}

// setSystemProxyLocked is SetSystemProxy for a caller that holds s.mu.
func (s *Service) setSystemProxyLocked(ctx context.Context, enabled bool) error {
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if enabled {
		port := s.servedMixedPort(settings)
		if port == 0 {
			return fmt.Errorf("%w: the system proxy needs a mixed port", ErrInvalid)
		}
		err = s.systemProxy.Enable(ctx, "127.0.0.1", port)
	} else if s.systemProxy.Pending() {
		err = s.systemProxy.Disable(ctx)
	}
	if err != nil {
		return err
	}
	settings.SystemProxy = enabled
	if err := s.saveSettings(ctx, settings); err != nil {
		return err
	}
	s.bump()
	return nil
}

func vergeDirectory(directory string) (string, error) {
	directory = strings.TrimSpace(directory)
	if directory == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("%w: home directory unknown: %v", ErrInvalid, err)
		}
		return filepath.Join(home, DefaultVergeDirectory), nil
	}
	if !filepath.IsAbs(directory) {
		return "", fmt.Errorf("%w: dir must be an absolute path", ErrInvalid)
	}
	return filepath.Clean(directory), nil
}
