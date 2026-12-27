package clientprofile

import (
	"context"
	"fmt"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/store"
)

const maxEnhancementBytes = 1 << 20

// Enhancement returns one layer's text; a layer never written is empty.
func (s *Service) Enhancement(ctx context.Context, scope string, kind Kind) (string, error) {
	if err := s.validScope(ctx, scope, kind); err != nil {
		return "", err
	}
	layers, err := s.layers(ctx, scope)
	if err != nil {
		return "", err
	}
	return layers[kind], nil
}

// SaveEnhancement validates a layer by compiling with it, saves it, and
// applies it when it belongs to the active profile or the global scope. A
// layer that does not compile is not saved (CLIENT_API §3.2).
func (s *Service) SaveEnhancement(ctx context.Context, scope string, kind Kind, content string, expected *uint64) error {
	if len(content) > maxEnhancementBytes {
		return fmt.Errorf("%w: enhancement exceeds %d bytes", ErrInvalid, maxEnhancementBytes)
	}
	if err := s.validScope(ctx, scope, kind); err != nil {
		return err
	}
	if err := ValidateLayer(kind, content); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return err
	}
	previous, err := s.layers(ctx, scope)
	if err != nil {
		return err
	}
	next := current
	applies := scope == ScopeGlobal || scope == current.settings.ActiveProfile
	switch {
	case scope == ScopeGlobal:
		next.globalLayers = withLayer(current.globalLayers, kind, content)
	case applies:
		next.profileLayers = withLayer(current.profileLayers, kind, content)
	default:
		// A layer of an inactive profile still has to compile against that
		// profile, so a broken layer never waits to fail at activation.
		profile, err := s.profile(ctx, scope)
		if err != nil {
			return err
		}
		next.profile = &profile
		next.profileLayers = withLayer(previous, kind, content)
		if _, err := next.compose(ctx); err != nil {
			return err
		}
	}
	return s.commit(ctx, next, applies,
		func(ctx context.Context) error { return s.putLayer(ctx, scope, kind, content) },
		func(ctx context.Context) error { return s.putLayer(ctx, scope, kind, previous[kind]) })
}

func (s *Service) putLayer(ctx context.Context, scope string, kind Kind, content string) error {
	return s.repository.PutClientEnhancement(ctx, store.ClientEnhancementRecord{
		Scope: scope, Kind: string(kind), Content: content, UpdatedAt: s.now().UTC(),
	})
}

// validScope accepts `global` (merge and script only, like Verge) or the id
// of an existing profile.
func (s *Service) validScope(ctx context.Context, scope string, kind Kind) error {
	if !ValidKind(kind) {
		return fmt.Errorf("%w: unknown enhancement kind %q", ErrInvalid, kind)
	}
	scope = strings.TrimSpace(scope)
	if scope == ScopeGlobal {
		if kind != KindMerge && kind != KindScript {
			return fmt.Errorf("%w: the global scope has only merge and script layers", ErrInvalid)
		}
		return nil
	}
	_, err := s.profile(ctx, scope)
	return err
}

func withLayer(layers map[Kind]string, kind Kind, content string) map[Kind]string {
	copied := make(map[Kind]string, len(layers)+1)
	for key, value := range layers {
		copied[key] = value
	}
	copied[kind] = content
	return copied
}
