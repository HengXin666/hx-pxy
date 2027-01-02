package clientprofile

import (
	"context"
	"fmt"
	"strings"
)

// ComposeInput is everything one compile of the active profile reads.
type ComposeInput struct {
	ProfileName    string
	Content        []byte
	ProfileLayers  map[Kind]string
	GlobalLayers   map[Kind]string
	ClientSettings Settings
}

// Compose runs the profile through its layers, then the global layers, in the
// order of CLIENT_API §3.2, and attaches the client overrides. It records the
// layer every rule came from so GET /rules can attribute it.
func Compose(ctx context.Context, input ComposeInput) (Document, error) {
	config, err := parseProfile(input.Content)
	if err != nil {
		return Document{}, compileFailed(fmt.Errorf("profile: %w", err))
	}
	sources := newRuleTracker(config, SourceProfile)
	for _, kind := range LayerOrder {
		if err := applyLayer(ctx, config, kind, input.ProfileLayers[kind], input.ProfileName); err != nil {
			return Document{}, compileFailed(fmt.Errorf("profile %s layer: %w", kind, err))
		}
		sources.observe(config, profileLayerSource(kind))
	}
	for _, kind := range GlobalLayerOrder {
		if err := applyLayer(ctx, config, kind, input.GlobalLayers[kind], input.ProfileName); err != nil {
			return Document{}, compileFailed(fmt.Errorf("global %s layer: %w", kind, err))
		}
		sources.observe(config, globalLayerSource(kind))
	}
	rules := asList(config["rules"])
	texts := make([]any, 0, len(rules))
	for _, rule := range rules {
		texts = append(texts, ruleText(rule))
	}
	config["rules"] = texts
	return Document{
		Config:        config,
		RuleSources:   sources.list(),
		Mode:          input.ClientSettings.Mode,
		TUN:           input.ClientSettings.TUN && input.ClientSettings.desktop(),
		Service:       !input.ClientSettings.desktop(),
		AllowLAN:      input.ClientSettings.AllowLAN,
		Ports:         input.ClientSettings.Ports,
		TUNBypass:     input.ClientSettings.TUNBypass,
		Strict:        input.ClientSettings.StrictMode,
		BlockPCDN:     input.ClientSettings.BlockPCDN,
		RouteGoogleAI: input.ClientSettings.RouteGoogleAI,
	}, nil
}

// applyLayer runs one layer in place. A script replaces the whole map, so the
// replacement is copied back into config's own map.
func applyLayer(ctx context.Context, config map[string]any, kind Kind, content, profileName string) error {
	if strings.TrimSpace(content) == "" {
		return nil
	}
	if kind == KindScript {
		result, err := RunScript(ctx, content, config, profileName)
		if err != nil {
			return err
		}
		for key := range config {
			delete(config, key)
		}
		for key, value := range result {
			config[key] = value
		}
		return nil
	}
	layer, err := ParseConfig([]byte(content))
	if err != nil {
		return err
	}
	switch kind {
	case KindMerge:
		ApplyMerge(config, layer)
	case KindRules:
		ApplyRules(config, parseSeqLayer(layer))
		applyRetarget(config, parseRetarget(layer["retarget"]))
	case KindProxies:
		ApplyNamed(config, "proxies", parseSeqLayer(layer))
	case KindGroups:
		ApplyNamed(config, "proxy-groups", parseSeqLayer(layer))
	default:
		return fmt.Errorf("unknown layer kind %q", kind)
	}
	return nil
}

// ValidateLayer checks that a layer's text parses as its kind, without
// running it against any profile.
func ValidateLayer(kind Kind, content string) error {
	if !ValidKind(kind) {
		return fmt.Errorf("%w: unknown enhancement kind %q", ErrInvalid, kind)
	}
	if kind == KindScript || strings.TrimSpace(content) == "" {
		return nil
	}
	if _, err := ParseConfig([]byte(content)); err != nil {
		return compileFailed(err)
	}
	return nil
}

// ruleTracker keeps the source of each rule across layers. After a layer, a
// rule whose text existed before keeps the earlier source (first unused
// occurrence wins); every other rule is the layer's own.
type ruleTracker struct {
	rules   []string
	sources []string
}

func newRuleTracker(config map[string]any, source string) *ruleTracker {
	tracker := &ruleTracker{}
	for _, rule := range asList(config["rules"]) {
		tracker.rules = append(tracker.rules, ruleText(rule))
		tracker.sources = append(tracker.sources, source)
	}
	return tracker
}

func (t *ruleTracker) observe(config map[string]any, layerSource string) {
	available := make(map[string][]string, len(t.rules))
	for index, rule := range t.rules {
		available[rule] = append(available[rule], t.sources[index])
	}
	next := asList(config["rules"])
	rules := make([]string, 0, len(next))
	sources := make([]string, 0, len(next))
	for _, rule := range next {
		text := ruleText(rule)
		source := layerSource
		if queue := available[text]; len(queue) > 0 {
			source = queue[0]
			available[text] = queue[1:]
		}
		rules = append(rules, text)
		sources = append(sources, source)
	}
	t.rules, t.sources = rules, sources
}

func (t *ruleTracker) list() []string { return append([]string(nil), t.sources...) }
