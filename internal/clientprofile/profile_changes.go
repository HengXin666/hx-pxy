package clientprofile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// ProfileChangesMetadataKey keeps, per profile, what its last successful refresh did to the node list.
const ProfileChangesMetadataKey = "client_profile_changes"

// maxChangeNames bounds the names kept per side; the counts stay exact.
const maxChangeNames = 8

// ProfileChange is what one successful refresh of a remote profile changed in its node list.
type ProfileChange struct {
	At           time.Time `json:"at"`
	Nodes        int       `json:"nodes"`
	Added        int       `json:"added"`
	Removed      int       `json:"removed"`
	AddedNames   []string  `json:"addedNames"`
	RemovedNames []string  `json:"removedNames"`
}

/*
订阅刷新记下节点增减 (总数, 新增, 移除, 各留前 8 个名字), 看板的订阅卡片显示
.agents/notes/implemented/feature/2026-12-31-board-subscription-change.md
*/
func diffProfileNodes(before, after []byte, at time.Time) ProfileChange {
	old, next := profileNodeNames(before), profileNodeNames(after)
	change := ProfileChange{At: at, Nodes: len(next), AddedNames: []string{}, RemovedNames: []string{}}
	for name := range next {
		if !old[name] {
			change.Added++
			change.AddedNames = append(change.AddedNames, name)
		}
	}
	for name := range old {
		if !next[name] {
			change.Removed++
			change.RemovedNames = append(change.RemovedNames, name)
		}
	}
	change.AddedNames, change.RemovedNames = firstSorted(change.AddedNames), firstSorted(change.RemovedNames)
	return change
}

func firstSorted(names []string) []string {
	sort.Strings(names)
	if len(names) > maxChangeNames {
		return names[:maxChangeNames]
	}
	return names
}

// profileNodeNames reads the proxies of a stored (always Clash YAML) profile; a document it cannot read has none.
func profileNodeNames(content []byte) map[string]bool {
	var doc struct {
		Proxies []any `yaml:"proxies"`
	}
	names := map[string]bool{}
	if yaml.Unmarshal(content, &doc) != nil {
		return names
	}
	for _, item := range doc.Proxies {
		if proxy, ok := item.(map[string]any); ok {
			if name := strings.TrimSpace(fmt.Sprint(proxy["name"])); proxy["name"] != nil && name != "" {
				names[name] = true
			}
		}
	}
	return names
}

func (s *Service) profileChanges(ctx context.Context) (map[string]ProfileChange, error) {
	raw, err := s.repository.GetMetadata(ctx, ProfileChangesMetadataKey)
	if errors.Is(err, store.ErrNotFound) || err == nil && strings.TrimSpace(raw) == "" {
		return map[string]ProfileChange{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load profile changes: %w", err)
	}
	all := map[string]ProfileChange{}
	if err := json.Unmarshal([]byte(raw), &all); err != nil {
		return nil, fmt.Errorf("decode profile changes: %w", err)
	}
	return all, nil
}

// recordProfileChange keeps the change of one profile, dropping profiles that no longer exist.
func (s *Service) recordProfileChange(ctx context.Context, id string, change ProfileChange) error {
	all, err := s.profileChanges(ctx)
	if err != nil {
		return err
	}
	all[id] = change
	profiles, err := s.repository.ListClientProfiles(ctx)
	if err != nil {
		return err
	}
	alive := map[string]bool{}
	for _, p := range profiles {
		alive[p.ID] = true
	}
	for key := range all {
		if !alive[key] && key != id {
			delete(all, key)
		}
	}
	encoded, err := json.Marshal(all)
	if err != nil {
		return err
	}
	return s.repository.SetMetadata(ctx, ProfileChangesMetadataKey, string(encoded))
}
