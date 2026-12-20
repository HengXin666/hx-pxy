package mihomo

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/dlclark/regexp2"
)

// Mihomo's include-all / include-all-proxies add every inline proxy of the
// document to a group. The merged document of the client layer also holds
// hx-pxy's own proxies (thousands of hx-node-* on a server), so a profile
// group with include-all would load-balance the user's traffic over server
// nodes. The merge spells the proxy part out instead, from the profile's
// own proxies only; the provider part stays include-all-providers.

// includeAllScope is what include-all may see in the merged document.
type includeAllScope struct {
	// proxies are the profile's inline proxy names, sorted the way Mihomo
	// sorts AllProxies (config/config.go parseProxies: slices.Sort).
	proxies []string
	// providers is the number of proxy-providers in the merged document
	// (Mihomo's AllProviders), only needed for the empty-fallback rule.
	providers int
}

// profileIncludeScope reads the scope from the profile and the document
// being merged. The profile's proxy-providers replace the document's (the
// key is copied over by mergeClientDocument), so the count is the profile's
// whenever it has the key.
func profileIncludeScope(document, profile map[string]any) includeAllScope {
	scope := includeAllScope{}
	for _, entry := range listOf(profile["proxies"]) {
		if mapping, ok := entry.(map[string]any); ok {
			scope.proxies = append(scope.proxies, proxyNameOf(mapping))
		}
	}
	slices.Sort(scope.proxies)
	if value, set := profile["proxy-providers"]; set {
		scope.providers = len(asMap(value))
	} else {
		scope.providers = len(asMap(document["proxy-providers"]))
	}
	return scope
}

// limitIncludeAll returns the group with include-all's proxy part replaced
// by the explicit names Mihomo would have added from the profile's proxies:
// include-all becomes include-all-providers, include-all-proxies is dropped,
// and the matching names follow the group's own proxies. It mirrors
// adapter/outboundgroup/parser.go ParseProxyGroup: `filter` splits on '`',
// each part is a regexp2 pattern; proxies are walked in AllProxies order and
// each one is added once for every pattern it matches (Mihomo does not
// de-duplicate, so neither does this); an empty result with no `use` takes
// empty-fallback. exclude-filter and
// exclude-type stay on the group: Mihomo applies them at run time
// (groupbase.go GetProxies) to every member, explicit ones included, so the
// outcome is the same. filter also stays, for the providers it still
// filters; Mihomo never filters the group's own (compatible) provider.
// A group without include-all is returned unchanged, and the profile's map
// is never modified.
/*
客户端层合并时, profile 组的 include-all 只看 profile 自己的节点, 不看 hx-pxy 的服务端节点
.agents/notes/implemented/bug-fix/2026-12-20-client-include-all-sees-profile-only.md
*/
func limitIncludeAll(entry any, scope includeAllScope) (any, error) {
	group, ok := entry.(map[string]any)
	if !ok {
		return entry, nil
	}
	all := truthy(group["include-all"])
	if !all && !truthy(group["include-all-proxies"]) {
		return entry, nil
	}
	useProviders := all || truthy(group["include-all-providers"])
	limited := maps.Clone(group)
	delete(limited, "include-all")
	delete(limited, "include-all-proxies")
	if useProviders {
		limited["include-all-providers"] = true
	}
	members := append([]any{}, listOf(group["proxies"])...)
	filter, _ := group["filter"].(string)
	if filter == "" {
		for _, name := range scope.proxies {
			members = append(members, name)
		}
	} else {
		patterns := strings.Split(filter, "`")
		expressions := make([]*regexp2.Regexp, 0, len(patterns))
		for _, pattern := range patterns {
			expression, err := regexp2.Compile(pattern, regexp2.None)
			if err != nil {
				return nil, fmt.Errorf("profile group %q: filter %q: %w", entryName(group), pattern, err)
			}
			expressions = append(expressions, expression)
		}
		for _, name := range scope.proxies {
			for _, expression := range expressions {
				if matched, _ := expression.MatchString(name); matched {
					members = append(members, name)
				}
			}
		}
	}
	uses := len(listOf(group["use"]))
	if useProviders {
		uses = scope.providers
	}
	if len(members) == 0 && uses == 0 {
		fallback, _ := group["empty-fallback"].(string)
		if fallback == "" {
			fallback = "COMPATIBLE"
		}
		members = []any{fallback}
	}
	if len(members) > 0 {
		limited["proxies"] = members
	} else {
		delete(limited, "proxies")
	}
	return limited, nil
}

// proxyNameOf is the name Mihomo gives the proxy: the field as written.
func proxyNameOf(mapping map[string]any) string {
	if name, ok := mapping["name"].(string); ok {
		return name
	}
	return fmt.Sprint(mapping["name"])
}

// truthy reads a boolean option the way Mihomo's weakly typed decoder does
// (common/structure decodeBool: a bool, or a non-zero number; a string is a
// format error there, so it never counts).
func truthy(value any) bool {
	switch typed := value.(type) {
	case bool:
		return typed
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case uint64:
		return typed != 0
	case float64:
		return typed != 0
	}
	return false
}
