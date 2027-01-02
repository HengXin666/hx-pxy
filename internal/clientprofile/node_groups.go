package clientprofile

// User node groups (CLIENT_API §3.4.4): groups the user builds from nodes of
// any subscription, kept in the active profile's groups layer `prepend`, so
// Mihomo picks among them (url-test, fallback, load-balance) or the user
// does (select).

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	defaultTestInterval = 300
	maxNodeGroupMembers = 10000
	maxNodeGroupName    = 64
)

// NodeGroup is one user group; the yaml tags are its proxy-groups entry.
type NodeGroup struct {
	Name      string   `json:"name" yaml:"name"`
	Type      string   `json:"type" yaml:"type"`
	Proxies   []string `json:"proxies" yaml:"proxies"`
	URL       string   `json:"url,omitempty" yaml:"url,omitempty"`
	Interval  int      `json:"interval,omitempty" yaml:"interval,omitempty"`
	Tolerance int      `json:"tolerance,omitempty" yaml:"tolerance,omitempty"`
	Strategy  string   `json:"strategy,omitempty" yaml:"strategy,omitempty"`
}

var nodeGroupTypes = map[string]bool{"select": true, "url-test": true, "fallback": true, "load-balance": true}

var loadBalanceStrategies = map[string]bool{"consistent-hashing": true, "round-robin": true, "sticky-sessions": true}

// normalize checks a group and fills the defaults its type needs
func (g *NodeGroup) normalize() error {
	g.Name, g.Type = strings.TrimSpace(g.Name), strings.TrimSpace(g.Type)
	switch upper := strings.ToUpper(g.Name); {
	case g.Name == "" || len(g.Name) > maxNodeGroupName || strings.ContainsAny(g.Name, ",\n"):
		return fmt.Errorf("%w: name is 1 to %d bytes without commas", ErrInvalid, maxNodeGroupName)
	case upper == "DIRECT" || upper == "REJECT" || upper == "REJECT-DROP" || upper == "PASS" || upper == "GLOBAL":
		return fmt.Errorf("%w: %s is a built-in name", ErrInvalid, g.Name)
	case !nodeGroupTypes[g.Type]:
		return fmt.Errorf("%w: type is select, url-test, fallback or load-balance", ErrInvalid)
	case len(g.Proxies) == 0 || len(g.Proxies) > maxNodeGroupMembers:
		return fmt.Errorf("%w: a group has 1 to %d members", ErrInvalid, maxNodeGroupMembers)
	}
	seen := make(map[string]bool, len(g.Proxies))
	for index, member := range g.Proxies {
		member = strings.TrimSpace(member)
		if member == "" || member == g.Name || seen[member] {
			return fmt.Errorf("%w: member %q is empty, repeated or the group itself", ErrInvalid, member)
		}
		seen[member] = true
		g.Proxies[index] = member
	}
	if g.Type == "select" {
		g.URL, g.Interval, g.Tolerance, g.Strategy = "", 0, 0, ""
		return nil
	}
	if g.URL == "" {
		g.URL = defaultTestURL
	}
	if parsed, err := url.Parse(g.URL); err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%w: url must be an http(s) URL", ErrInvalid)
	}
	if g.Interval == 0 {
		g.Interval = defaultTestInterval
	}
	if g.Interval < 10 || g.Interval > 86400 || g.Tolerance < 0 || g.Tolerance > 10000 {
		return fmt.Errorf("%w: interval is 10 to 86400 s and tolerance 0 to 10000 ms", ErrInvalid)
	}
	if g.Type != "url-test" {
		g.Tolerance = 0
	}
	if g.Type != "load-balance" {
		g.Strategy = ""
	} else if g.Strategy == "" {
		g.Strategy = "consistent-hashing"
	} else if !loadBalanceStrategies[g.Strategy] {
		return fmt.Errorf("%w: strategy is consistent-hashing, round-robin or sticky-sessions", ErrInvalid)
	}
	return nil
}

// NodeGroups lists the active profile's user groups in layer order.
func (s *Service) NodeGroups(ctx context.Context) ([]NodeGroup, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	groups := []NodeGroup{}
	if settings.ActiveProfile == "" {
		return groups, nil
	}
	layers, err := s.layers(ctx, settings.ActiveProfile)
	if err != nil {
		return nil, err
	}
	_, list, err := prependList(layers[KindGroups])
	if err != nil {
		return nil, compileFailed(fmt.Errorf("groups layer: %w", err))
	}
	for _, node := range list.Content {
		var group NodeGroup
		if node.Kind == yaml.MappingNode && node.Decode(&group) == nil && group.Name != "" {
			groups = append(groups, group)
		}
	}
	return groups, nil
}

func userGroupNames(content string) []string {
	_, list, err := prependList(content)
	if err != nil {
		return nil
	}
	var names []string
	for _, node := range list.Content {
		var group NodeGroup
		if node.Kind == yaml.MappingNode && node.Decode(&group) == nil && group.Name != "" {
			names = append(names, group.Name)
		}
	}
	return names
}

// PutNodeGroup creates or replaces one user group and applies it.
func (s *Service) PutNodeGroup(ctx context.Context, group NodeGroup, expected *uint64) (NodeGroup, error) {
	if err := group.normalize(); err != nil {
		return NodeGroup{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return NodeGroup{}, err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return NodeGroup{}, err
	}
	if current.profile == nil {
		return NodeGroup{}, fmt.Errorf("%w: no active profile", ErrInvalid)
	}
	previous := current.profileLayers[KindGroups]
	document, err := current.compose(ctx)
	if err != nil {
		return NodeGroup{}, err
	}
	user := false
	for _, name := range userGroupNames(previous) {
		user = user || name == group.Name
	}
	if !user && hasGroup(document.Config, group.Name) || !user && validTarget(document.Config, group.Name) {
		return NodeGroup{}, NameConflict(fmt.Errorf("%q is already a group or node of the profile", group.Name))
	}
	for _, member := range group.Proxies {
		if !validTarget(document.Config, member) {
			return NodeGroup{}, fmt.Errorf("%w: no node or group named %q", ErrInvalid, member)
		}
	}
	layer, err := putPrepend(previous, group)
	if err != nil {
		return NodeGroup{}, compileFailed(fmt.Errorf("groups layer: %w", err))
	}
	next := current
	next.profileLayers = withLayer(current.profileLayers, KindGroups, layer)
	scope := current.profile.ID
	if err := s.commit(ctx, next, true,
		func(ctx context.Context) error { return s.putLayer(ctx, scope, KindGroups, layer) },
		func(ctx context.Context) error { return s.putLayer(ctx, scope, KindGroups, previous) }); err != nil {
		return NodeGroup{}, err
	}
	s.events.notifyGroups()
	return group, nil
}

// DeleteNodeGroup removes one user group; a group rules or other groups
// still name is refused with the list, like DeleteGroup.
func (s *Service) DeleteNodeGroup(ctx context.Context, name string, expected *uint64) error {
	name = strings.TrimSpace(name)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return err
	}
	if current.profile == nil {
		return ErrNotFound
	}
	previous := current.profileLayers[KindGroups]
	layer, removed, err := dropPrepend(previous, name)
	if err != nil {
		return compileFailed(fmt.Errorf("groups layer: %w", err))
	}
	if !removed {
		return ErrNotFound
	}
	document, err := current.compose(ctx)
	if err != nil {
		return err
	}
	if refs := GroupReferences(document.Config, name); len(refs) > 0 {
		shown := refs
		if len(shown) > maxReferences {
			shown = shown[:maxReferences]
		}
		return &GroupReferencedError{Group: name, References: shown, Total: len(refs)}
	}
	next := current
	next.profileLayers = withLayer(current.profileLayers, KindGroups, layer)
	scope := current.profile.ID
	if err := s.commit(ctx, next, true,
		func(ctx context.Context) error { return s.putLayer(ctx, scope, KindGroups, layer) },
		func(ctx context.Context) error { return s.putLayer(ctx, scope, KindGroups, previous) }); err != nil {
		return err
	}
	s.events.notifyGroups()
	return nil
}

// prependList finds (or adds) the layer's `prepend` sequence.
func prependList(content string) (*yaml.Node, *yaml.Node, error) {
	document, root, err := layerRoot(content)
	if err != nil {
		return nil, nil, err
	}
	for index := 0; index+1 < len(root.Content); index += 2 {
		if root.Content[index].Value != "prepend" {
			continue
		}
		list := root.Content[index+1]
		if list.Kind == yaml.ScalarNode && (list.Tag == "!!null" || list.Value == "") {
			*list = yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		}
		if list.Kind != yaml.SequenceNode {
			return nil, nil, fmt.Errorf("`prepend` must be a list")
		}
		return document, list, nil
	}
	list := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
	root.Content = append(root.Content, scalar("prepend"), list)
	return document, list, nil
}

func putPrepend(content string, group NodeGroup) (string, error) {
	document, list, err := prependList(content)
	if err != nil {
		return "", err
	}
	var entry yaml.Node
	if err := entry.Encode(group); err != nil {
		return "", err
	}
	for index, node := range list.Content {
		if node.Kind == yaml.MappingNode && itemNameNode(node) == group.Name {
			list.Content[index] = &entry
			return encodeLayer(document)
		}
	}
	list.Style = 0
	list.Content = append(list.Content, &entry)
	return encodeLayer(document)
}

func dropPrepend(content, name string) (string, bool, error) {
	document, list, err := prependList(content)
	if err != nil {
		return "", false, err
	}
	for index, node := range list.Content {
		if node.Kind == yaml.MappingNode && itemNameNode(node) == name {
			list.Content = append(list.Content[:index], list.Content[index+1:]...)
			out, err := encodeLayer(document)
			return out, true, err
		}
	}
	return content, false, nil
}

func itemNameNode(node *yaml.Node) string {
	for index := 0; index+1 < len(node.Content); index += 2 {
		if node.Content[index].Value == "name" {
			return strings.TrimSpace(node.Content[index+1].Value)
		}
	}
	return ""
}
