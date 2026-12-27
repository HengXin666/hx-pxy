package clientprofile

// Removing proxy groups from the 代理 page (CLIENT_API §3.3.1): hiding is a
// per-profile view preference the daemon keeps so every front end and every
// restart agrees; deleting writes the active profile's groups layer, so it is
// an ordinary, visible, revertible enhancement.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// HiddenGroupsMetadataKey holds {"<profile id>": ["group", …]}.
const HiddenGroupsMetadataKey = "client_hidden_groups"

// maxReferences bounds the list a refused delete returns.
const maxReferences = 50

// HiddenGroups is the active profile's hidden group names, sorted.
type HiddenGroups struct {
	Profile string   `json:"profile"`
	Names   []string `json:"names"`
}

// GroupReference is one thing that still points at a group.
type GroupReference struct {
	Kind string `json:"kind"` // rule | sub-rule | group | proxy | listener
	Name string `json:"name"` // the rule text, or the referring group / proxy / listener name
}

// GroupReferencedError refuses a delete that would leave dangling references.
type GroupReferencedError struct {
	Group      string
	References []GroupReference
	Total      int
}

/*
代理页去掉不要的代理组: 隐藏存守护进程, 删除写当前 profile 的 groups 增强层
.agents/notes/implemented/feature/2026-12-19-client-group-hide-delete.md
*/
func (e *GroupReferencedError) Error() string {
	return fmt.Sprintf("group %q is still referenced by %d rule(s) or group(s)", e.Group, e.Total)
}

// DeleteGroupResult says which layer now carries the delete.
type DeleteGroupResult struct {
	Group string `json:"group"`
	Scope string `json:"scope"`
	Kind  Kind   `json:"kind"`
}

func (s *Service) hiddenByProfile(ctx context.Context) (map[string][]string, error) {
	raw, err := s.repository.GetMetadata(ctx, HiddenGroupsMetadataKey)
	if errors.Is(err, store.ErrNotFound) || err == nil && strings.TrimSpace(raw) == "" {
		return map[string][]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load hidden groups: %w", err)
	}
	all := map[string][]string{}
	if err := json.Unmarshal([]byte(raw), &all); err != nil {
		return nil, fmt.Errorf("decode hidden groups: %w", err)
	}
	return all, nil
}

// HiddenGroups lists the hidden groups of the active profile.
func (s *Service) HiddenGroups(ctx context.Context) (HiddenGroups, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return HiddenGroups{}, err
	}
	all, err := s.hiddenByProfile(ctx)
	if err != nil {
		return HiddenGroups{}, err
	}
	names := append([]string{}, all[settings.ActiveProfile]...)
	sort.Strings(names)
	return HiddenGroups{Profile: settings.ActiveProfile, Names: names}, nil
}

// SetGroupHidden hides or shows one group of the active profile.
func (s *Service) SetGroupHidden(ctx context.Context, name string, hidden bool, expected *uint64) (HiddenGroups, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return HiddenGroups{}, fmt.Errorf("%w: group name is required", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return HiddenGroups{}, err
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return HiddenGroups{}, err
	}
	if settings.ActiveProfile == "" {
		return HiddenGroups{}, fmt.Errorf("%w: no active profile", ErrInvalid)
	}
	if hidden && s.dataplane != nil {
		if err := s.requireGroup(ctx, name); err != nil {
			return HiddenGroups{}, err
		}
	}
	all, err := s.hiddenByProfile(ctx)
	if err != nil {
		return HiddenGroups{}, err
	}
	set := map[string]struct{}{}
	for _, existing := range all[settings.ActiveProfile] {
		set[existing] = struct{}{}
	}
	if hidden {
		set[name] = struct{}{}
	} else {
		delete(set, name)
	}
	names := make([]string, 0, len(set))
	for existing := range set {
		names = append(names, existing)
	}
	sort.Strings(names)
	if len(names) == 0 {
		delete(all, settings.ActiveProfile)
	} else {
		all[settings.ActiveProfile] = names
	}
	encoded, err := json.Marshal(all)
	if err != nil {
		return HiddenGroups{}, err
	}
	if err := s.repository.SetMetadata(ctx, HiddenGroupsMetadataKey, string(encoded)); err != nil {
		return HiddenGroups{}, err
	}
	s.bump()
	s.events.notifyGroups()
	return HiddenGroups{Profile: settings.ActiveProfile, Names: names}, nil
}

func (s *Service) requireGroup(ctx context.Context, name string) error {
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return err
	}
	for _, group := range groups {
		if group.Name == name {
			return nil
		}
	}
	return ErrNotFound
}

// markHidden sets UserHidden on the groups the active profile hides.
func (s *Service) markHidden(ctx context.Context, groups []Group) []Group {
	hidden, err := s.HiddenGroups(ctx)
	if err != nil {
		s.logger.Warn("load hidden groups failed", "component", "clientprofile", "error", err)
		return groups
	}
	set := make(map[string]struct{}, len(hidden.Names))
	for _, name := range hidden.Names {
		set[name] = struct{}{}
	}
	for index := range groups {
		_, groups[index].UserHidden = set[groups[index].Name]
	}
	return groups
}

// DeleteGroup removes a group of the active profile by adding it to that
// profile's groups layer `delete` list. A group that rules, other groups,
// proxies (dialer-proxy) or listeners still name is refused with the list,
// so the delete never silently re-routes traffic.
func (s *Service) DeleteGroup(ctx context.Context, name string, expected *uint64) (DeleteGroupResult, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return DeleteGroupResult{}, fmt.Errorf("%w: group name is required", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return DeleteGroupResult{}, err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return DeleteGroupResult{}, err
	}
	if current.profile == nil {
		return DeleteGroupResult{}, fmt.Errorf("%w: no active profile", ErrInvalid)
	}
	document, err := current.compose(ctx)
	if err != nil {
		return DeleteGroupResult{}, err
	}
	if !hasGroup(document.Config, name) {
		return DeleteGroupResult{}, ErrNotFound
	}
	if refs := GroupReferences(document.Config, name); len(refs) > 0 {
		shown := refs
		if len(shown) > maxReferences {
			shown = shown[:maxReferences]
		}
		return DeleteGroupResult{}, &GroupReferencedError{Group: name, References: shown, Total: len(refs)}
	}
	previous := current.profileLayers[KindGroups]
	layer, err := addSeqDelete(previous, name)
	if err != nil {
		return DeleteGroupResult{}, compileFailed(fmt.Errorf("groups layer: %w", err))
	}
	next := current
	next.profileLayers = withLayer(current.profileLayers, KindGroups, layer)
	scope := current.profile.ID
	if err := s.commit(ctx, next, true,
		func(ctx context.Context) error { return s.putLayer(ctx, scope, KindGroups, layer) },
		func(ctx context.Context) error { return s.putLayer(ctx, scope, KindGroups, previous) }); err != nil {
		return DeleteGroupResult{}, err
	}
	s.events.notifyGroups()
	return DeleteGroupResult{Group: name, Scope: scope, Kind: KindGroups}, nil
}

func hasGroup(config map[string]any, name string) bool {
	for _, entry := range asList(config["proxy-groups"]) {
		if itemName(entry) == name {
			return true
		}
	}
	return false
}
