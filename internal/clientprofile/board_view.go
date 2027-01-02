package clientprofile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// NodeTagsMetadataKey holds the user's node tags: {"<profile id>": {"<node>": ["tag", …]}}.
const NodeTagsMetadataKey = "client_node_tags"

// BoardGroupsView is GET /board/groups: every group with its health, traffic and users, and the
// subscription they all come from with its update state.
// BoardSubscription is the active profile as the board shows it: its view and what the last successful refresh did
// to its node list (nil before the first refresh this version saw).
type BoardSubscription struct {
	ProfileView
	LastChange *ProfileChange `json:"lastChange"`
}

type BoardGroupsView struct {
	Window       usage.Window              `json:"window"`
	Subscription *BoardSubscription        `json:"subscription"`
	Groups       []UsageGroup              `json:"groups"`
	Consumers    map[string]usage.Identity `json:"consumers"`
}

// BoardJoins reads what the 节点 board joins onto the group list: traffic in the window, IP audits, stored
// speeds and the active profile's tags.
/*
节点看板: 守护进程一次读共享组列表, 拼上用量, 验货与标签, 分页筛选后只回一页
.agents/notes/implemented/feature/2026-12-30-node-board.md
*/
func (s *Service) BoardJoins(ctx context.Context, window usage.Window) (board.Joins, error) {
	joins := board.Joins{Usage: map[string]usage.FlowView{}, IP: map[string]board.IP{}, Tags: map[string][]string{},
		Speed: map[string]board.Speed{}}
	if s.usage != nil {
		if _, _, err := s.sample(ctx); err != nil && !errors.Is(err, ErrDataplaneNotReady) {
			return board.Joins{}, err
		}
		joins.Usage = s.usage.NodeUsage(s.now(), window)
	}
	audits, err := s.IPAudits(ctx, "", "")
	if err != nil {
		return board.Joins{}, err
	}
	for _, audit := range audits {
		joins.IP[audit.Node] = board.IP{ExitIP: audit.ExitIP, Type: audit.Type, Grade: audit.Grade, Tags: audit.Tags,
			Country: audit.Country, Origin: audit.Origin, Band: string(audit.Band), CheckedAt: audit.CheckedAt}
	}
	speeds, err := s.NodeSpeeds(ctx)
	if err != nil {
		return board.Joins{}, err
	}
	for name, speed := range speeds {
		joins.Speed[name] = board.Speed{MedianBytesPerSec: speed.MedianBytesPerSec, MinBytesPerSec: speed.MinBytesPerSec,
			VideoMinBytesPerSec: speed.VideoMinBytesPerSec, VideoBand: speed.VideoBand, Source: speed.Source, TestedAt: speed.TestedAt}
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return board.Joins{}, err
	}
	all, err := s.nodeTags(ctx)
	if err != nil {
		return board.Joins{}, err
	}
	if tags := all[settings.ActiveProfile]; tags != nil {
		joins.Tags = tags
	}
	return joins, nil
}

// Consumers names the consumer keys a page refers to, for its icons and labels.
func (s *Service) Consumers(keys ...[]string) map[string]usage.Identity {
	out := map[string]usage.Identity{}
	if s.usage == nil {
		return out
	}
	for _, list := range keys {
		for _, key := range list {
			if _, done := out[key]; done {
				continue
			}
			if id, ok := s.usage.Consumer(key); ok {
				out[key] = id
			}
		}
	}
	return out
}

// BoardGroups joins the group list with its traffic and users in the window and the active subscription.
func (s *Service) BoardGroups(ctx context.Context, groups []Group, window usage.Window) (BoardGroupsView, error) {
	out := BoardGroupsView{Window: window, Groups: []UsageGroup{}, Consumers: map[string]usage.Identity{}}
	if s.usage != nil {
		if _, _, err := s.sample(ctx); err != nil && !errors.Is(err, ErrDataplaneNotReady) {
			return BoardGroupsView{}, err
		}
		view := s.usage.View(s.now(), window)
		out.Groups = joinGroups(groups, view.Groups, len(view.Series))
	} else {
		out.Groups = joinGroups(groups, nil, 0)
	}
	keys := make([][]string, 0, 2*len(out.Groups))
	for _, group := range out.Groups {
		keys = append(keys, group.Consumers, group.Recent)
	}
	out.Consumers = s.Consumers(keys...)
	settings, err := s.Settings(ctx)
	if err != nil {
		return BoardGroupsView{}, err
	}
	if settings.ActiveProfile != "" {
		profile, err := s.profile(ctx, settings.ActiveProfile)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return BoardGroupsView{}, err
		}
		if err == nil {
			changes, err := s.profileChanges(ctx)
			if err != nil {
				return BoardGroupsView{}, err
			}
			sub := BoardSubscription{ProfileView: viewOf(profile)}
			if change, ok := changes[profile.ID]; ok {
				sub.LastChange = &change
			}
			out.Subscription = &sub
		}
	}
	return out, nil
}

// DisabledNodes is the `delete` list of the active profile's proxies layer: the nodes the user turned off.
func (s *Service) DisabledNodes(ctx context.Context) ([]string, error) {
	settings, err := s.Settings(ctx)
	if err != nil || settings.ActiveProfile == "" {
		return []string{}, err
	}
	layers, err := s.layers(ctx, settings.ActiveProfile)
	if err != nil {
		return nil, err
	}
	return seqDeleteNames(layers[KindProxies])
}

func seqDeleteNames(content string) ([]string, error) {
	var layer struct {
		Delete []any `yaml:"delete"`
	}
	if strings.TrimSpace(content) == "" {
		return []string{}, nil
	}
	if err := yaml.Unmarshal([]byte(content), &layer); err != nil {
		return nil, fmt.Errorf("proxies layer: %w", err)
	}
	names := make([]string, 0, len(layer.Delete))
	for _, item := range layer.Delete {
		if name := strings.TrimSpace(fmt.Sprint(item)); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

func (s *Service) nodeTags(ctx context.Context) (map[string]map[string][]string, error) {
	raw, err := s.repository.GetMetadata(ctx, NodeTagsMetadataKey)
	if errors.Is(err, store.ErrNotFound) || err == nil && strings.TrimSpace(raw) == "" {
		return map[string]map[string][]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load node tags: %w", err)
	}
	all := map[string]map[string][]string{}
	if err := json.Unmarshal([]byte(raw), &all); err != nil {
		return nil, fmt.Errorf("decode node tags: %w", err)
	}
	return all, nil
}
