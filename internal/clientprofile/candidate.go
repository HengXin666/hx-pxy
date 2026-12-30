package clientprofile

import (
	"context"
	"errors"
)

// ClientDocument is what the data plane compiler merges with the control
// plane's own document: the active profile through every layer, plus the
// client overrides.
func (s *Service) ClientDocument(ctx context.Context) (Document, error) {
	if composed := s.composed.Load(); composed != nil {
		return composed.clone(), nil
	}
	candidate, err := s.loadCandidate(ctx)
	if err != nil {
		return Document{}, err
	}
	return candidate.compose(ctx)
}

// candidate is the full input of one compile; writes edit a copy, validate
// it, and only then persist.
type candidate struct {
	settings      Settings
	profile       *Profile
	profileLayers map[Kind]string
	globalLayers  map[Kind]string
	// classGroups are the automatic IP audit groups (ip_audit_classes.go)
	classGroups []classGroup
}

func (s *Service) loadCandidate(ctx context.Context) (candidate, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return candidate{}, err
	}
	result := candidate{settings: settings, profileLayers: map[Kind]string{}, classGroups: s.classGroups(ctx)}
	if result.globalLayers, err = s.layers(ctx, ScopeGlobal); err != nil {
		return candidate{}, err
	}
	if settings.ActiveProfile == "" {
		return result, nil
	}
	profile, err := s.profile(ctx, settings.ActiveProfile)
	if errors.Is(err, ErrNotFound) {
		return result, nil
	}
	if err != nil {
		return candidate{}, err
	}
	result.profile = &profile
	if result.profileLayers, err = s.layers(ctx, profile.ID); err != nil {
		return candidate{}, err
	}
	return result, nil
}

func (c candidate) compose(ctx context.Context) (Document, error) {
	input := ComposeInput{ProfileLayers: c.profileLayers, GlobalLayers: c.globalLayers, ClientSettings: c.settings}
	if c.profile != nil {
		input.ProfileName = c.profile.Name
		input.Content = c.profile.Content
	} else {
		input.ProfileLayers = nil
	}
	document, err := Compose(ctx, input)
	if err != nil {
		return Document{}, err
	}
	addClassGroups(document.Config, c.classGroups)
	return document, nil
}

func (s *Service) layers(ctx context.Context, scope string) (map[Kind]string, error) {
	records, err := s.repository.ListClientEnhancements(ctx, scope)
	if err != nil {
		return nil, err
	}
	layers := make(map[Kind]string, len(records))
	for _, record := range records {
		layers[Kind(record.Kind)] = record.Content
	}
	return layers, nil
}

// applyComposed applies the document commit just validated without composing
// it again: the store already holds it, so ClientDocument serves it until the
// apply ends. An undo after a failed apply composes the restored state.
func (s *Service) applyComposed(ctx context.Context, profileID string, document Document) error {
	s.composed.Store(&document)
	defer s.composed.Store(nil)
	return s.apply(ctx, profileID)
}
