package clientprofile

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
)

// BoardAction is what POST /board/batch does to the selected nodes.
type BoardAction string

const (
	BoardTag     BoardAction = "tag"     // add Tag to each node (the user's own tag, kept per profile)
	BoardUntag   BoardAction = "untag"   // remove Tag
	BoardDisable BoardAction = "disable" // add to the proxies layer's delete list: gone from every group
	BoardEnable  BoardAction = "enable"  // take off that list
	BoardToGroup BoardAction = "group"   // add to the select group Group of the groups layer, creating it
)

// maxTagLength bounds one tag; tags are labels, not notes.
const maxTagLength = 32

// BoardBatchRequest names the nodes and what to do; the API resolves a filter into Names first.
type BoardBatchRequest struct {
	Action BoardAction
	Names  []string
	Tag    string
	Group  string
}

// BoardBatchResult says how many nodes changed and, for layer edits, which layer now carries it.
type BoardBatchResult struct {
	Action  BoardAction `json:"action"`
	Changed int         `json:"changed"`
	Scope   string      `json:"scope,omitempty"`
	Kind    Kind        `json:"kind,omitempty"`
}

// BoardBatch applies one action to many nodes. Tags only touch metadata; disable, enable and group write
// an ordinary, visible enhancement layer of the active profile, compiled and applied like any edit.
/*
批量操作: 标签存元数据, 停用 / 启用 / 建组写当前 profile 的增强层, 可在 配置 → 增强 里看到并撤销
.agents/notes/implemented/feature/2026-12-30-node-board.md
*/
func (s *Service) BoardBatch(ctx context.Context, request BoardBatchRequest, expected *uint64) (BoardBatchResult, error) {
	names := cleanNames(request.Names)
	if len(names) == 0 {
		return BoardBatchResult{}, fmt.Errorf("%w: no nodes selected", ErrInvalid)
	}
	if len(names) > board.MaxNames {
		return BoardBatchResult{}, fmt.Errorf("%w: at most %d nodes per batch", ErrInvalid, board.MaxNames)
	}
	switch request.Action {
	case BoardTag, BoardUntag:
		tag := strings.TrimSpace(request.Tag)
		if tag == "" || len([]rune(tag)) > maxTagLength {
			return BoardBatchResult{}, fmt.Errorf("%w: tag must be 1 to %d characters", ErrInvalid, maxTagLength)
		}
		return s.tagNodes(ctx, names, tag, request.Action == BoardTag)
	case BoardDisable, BoardEnable:
		return s.editLayer(ctx, KindProxies, expected, request.Action, func(content string) (string, int, error) {
			return editSeqDelete(content, names, request.Action == BoardDisable)
		})
	case BoardToGroup:
		group := strings.TrimSpace(request.Group)
		if group == "" {
			return BoardBatchResult{}, fmt.Errorf("%w: group name is required", ErrInvalid)
		}
		return s.editLayer(ctx, KindGroups, expected, request.Action, func(content string) (string, int, error) {
			return addToLayerGroup(content, group, names)
		})
	}
	return BoardBatchResult{}, fmt.Errorf("%w: unknown action %q", ErrInvalid, request.Action)
}

func cleanNames(names []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	for _, name := range names {
		if name = strings.TrimSpace(name); name != "" && !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func (s *Service) tagNodes(ctx context.Context, names []string, tag string, add bool) (BoardBatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	settings, err := s.Settings(ctx)
	if err != nil {
		return BoardBatchResult{}, err
	}
	if settings.ActiveProfile == "" {
		return BoardBatchResult{}, fmt.Errorf("%w: no active profile", ErrInvalid)
	}
	all, err := s.nodeTags(ctx)
	if err != nil {
		return BoardBatchResult{}, err
	}
	tags := all[settings.ActiveProfile]
	if tags == nil {
		tags = map[string][]string{}
	}
	changed := 0
	for _, name := range names {
		current := tags[name]
		has := containsString(current, tag)
		switch {
		case add && !has:
			current = append(append([]string{}, current...), tag)
			sort.Strings(current)
		case !add && has:
			kept := make([]string, 0, len(current)-1)
			for _, existing := range current {
				if existing != tag {
					kept = append(kept, existing)
				}
			}
			current = kept
		default:
			continue
		}
		changed++
		if len(current) == 0 {
			delete(tags, name)
		} else {
			tags[name] = current
		}
	}
	if changed == 0 {
		return BoardBatchResult{Action: map[bool]BoardAction{true: BoardTag, false: BoardUntag}[add]}, nil
	}
	if len(tags) == 0 {
		delete(all, settings.ActiveProfile)
	} else {
		all[settings.ActiveProfile] = tags
	}
	encoded, err := json.Marshal(all)
	if err != nil {
		return BoardBatchResult{}, err
	}
	if err := s.repository.SetMetadata(ctx, NodeTagsMetadataKey, string(encoded)); err != nil {
		return BoardBatchResult{}, err
	}
	return BoardBatchResult{Action: map[bool]BoardAction{true: BoardTag, false: BoardUntag}[add], Changed: changed}, nil
}

// editLayer rewrites one layer of the active profile and commits it like DeleteGroup does.
func (s *Service) editLayer(ctx context.Context, kind Kind, expected *uint64, action BoardAction,
	edit func(string) (string, int, error)) (BoardBatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return BoardBatchResult{}, err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return BoardBatchResult{}, err
	}
	if current.profile == nil {
		return BoardBatchResult{}, fmt.Errorf("%w: no active profile", ErrInvalid)
	}
	previous := current.profileLayers[kind]
	layer, changed, err := edit(previous)
	if err != nil {
		return BoardBatchResult{}, compileFailed(fmt.Errorf("%s layer: %w", kind, err))
	}
	scope := current.profile.ID
	result := BoardBatchResult{Action: action, Changed: changed, Scope: scope, Kind: kind}
	if changed == 0 {
		return result, nil
	}
	next := current
	next.profileLayers = withLayer(current.profileLayers, kind, layer)
	if err := s.commit(ctx, next, true,
		func(ctx context.Context) error { return s.putLayer(ctx, scope, kind, layer) },
		func(ctx context.Context) error { return s.putLayer(ctx, scope, kind, previous) }); err != nil {
		return BoardBatchResult{}, err
	}
	s.events.notifyGroups()
	return result, nil
}

// editSeqDelete adds names to, or removes them from, the `delete` list of a proxies layer; the rest of the
// layer keeps its text.
func editSeqDelete(content string, names []string, add bool) (string, int, error) {
	document, root, err := layerRoot(content)
	if err != nil {
		return "", 0, err
	}
	list := mappingSeq(root, "delete")
	present := map[string]bool{}
	for _, item := range list.Content {
		present[strings.TrimSpace(item.Value)] = true
	}
	changed := 0
	if add {
		for _, name := range names {
			if !present[name] {
				present[name] = true
				list.Content = append(list.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: name})
				changed++
			}
		}
	} else {
		drop := map[string]bool{}
		for _, name := range names {
			drop[name] = true
		}
		kept := list.Content[:0]
		for _, item := range list.Content {
			if drop[strings.TrimSpace(item.Value)] {
				changed++
				continue
			}
			kept = append(kept, item)
		}
		list.Content = kept
	}
	if changed == 0 {
		return content, 0, nil
	}
	out, err := encodeLayer(document)
	return out, changed, err
}

// addToLayerGroup adds names to the select group `group` in the layer's prepend list, creating the group
// when the layer has none by that name. A group of the subscription is not edited: it would be rewritten
// at the next refresh, so the caller picks a group of their own.
func addToLayerGroup(content, group string, names []string) (string, int, error) {
	document, root, err := layerRoot(content)
	if err != nil {
		return "", 0, err
	}
	prepend := mappingSeq(root, "prepend")
	var members *yaml.Node
	for _, entry := range prepend.Content {
		if entry.Kind != yaml.MappingNode || mappingScalar(entry, "name") != group {
			continue
		}
		members = mappingSeq(entry, "proxies")
	}
	if members == nil {
		entry := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		entry.Content = append(entry.Content,
			scalar("name"), scalar(group), scalar("type"), scalar("select"))
		members = mappingSeq(entry, "proxies")
		prepend.Content = append(prepend.Content, entry)
	}
	present := map[string]bool{}
	for _, item := range members.Content {
		present[item.Value] = true
	}
	changed := 0
	for _, name := range names {
		if !present[name] {
			present[name] = true
			members.Content = append(members.Content, scalar(name))
			changed++
		}
	}
	if changed == 0 {
		return content, 0, nil
	}
	out, err := encodeLayer(document)
	return out, changed, err
}

func layerRoot(content string) (*yaml.Node, *yaml.Node, error) {
	document := &yaml.Node{}
	if err := yaml.Unmarshal([]byte(content), document); err != nil {
		return nil, nil, fmt.Errorf("parse YAML: %w", err)
	}
	if document.Kind == 0 || len(document.Content) == 0 {
		document = &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	root := document.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, nil, fmt.Errorf("layer must be a mapping")
	}
	return document, root, nil
}

// mappingSeq is the sequence under key, created (or reset from null) when missing.
func mappingSeq(mapping *yaml.Node, key string) *yaml.Node {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value != key {
			continue
		}
		value := mapping.Content[index+1]
		if value.Kind != yaml.SequenceNode {
			*value = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		}
		value.Style = 0
		return value
	}
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	mapping.Content = append(mapping.Content, scalar(key), list)
	return list
}

func mappingScalar(mapping *yaml.Node, key string) string {
	for index := 0; index+1 < len(mapping.Content); index += 2 {
		if mapping.Content[index].Value == key {
			return mapping.Content[index+1].Value
		}
	}
	return ""
}

func scalar(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func encodeLayer(document *yaml.Node) (string, error) {
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	if err := encoder.Encode(document); err != nil {
		return "", err
	}
	if err := encoder.Close(); err != nil {
		return "", err
	}
	return out.String(), nil
}
