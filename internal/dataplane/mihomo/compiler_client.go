package mihomo

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// ClientSource supplies the desktop profile document in the client profile.
type ClientSource interface {
	ClientDocument(ctx context.Context) (clientprofile.Document, error)
}

// SetClientSource turns on the client profile merge.
func (c *Compiler) SetClientSource(source ClientSource) { c.client = source }

// SetClientOptional makes the client layer optional: a document whose client
// merge fails (name_conflict, a client port already taken) is compiled
// without the layer instead of failing, so the server's listeners and the
// consumers on them keep running. The reason is reported in
// Compiled.ClientLayerError and the data plane status. Used by a server
// profile with HX_PXY_CLIENT_LAYER=1; the client profile keeps failing the
// compile, because there the profile is the point. Validation of a client
// change (compileWith with an override) always fails on a conflict.
/*
桌面守护进程 = 19090 上的 server 形态 hx-pxyd 加客户端层
.agents/notes/implemented/architecture/2026-12-19-client-layer-on-server.md
*/
func (c *Compiler) SetClientOptional(optional bool) { c.clientOptional = optional }

// clientMergeError is a failure of the client merge step, as opposed to a
// failure of the control plane's own document.
type clientMergeError struct{ err error }

func (e *clientMergeError) Error() string { return e.err.Error() }
func (e *clientMergeError) Unwrap() error { return e.err }

// compileServing compiles the document the data plane runs.
func (c *Compiler) compileServing(ctx context.Context, hub EntryHub) (Compiled, error) {
	clientDocument, tunWithheld, err := c.loadClientDocument(ctx, nil)
	if err != nil {
		if !c.clientOptional {
			return Compiled{}, err
		}
		compiled, serverErr := c.compileDocument(ctx, hub, nil)
		compiled.ClientLayerError = "client layer unavailable: " + err.Error()
		return compiled, serverErr
	}
	compiled, err := c.compileDocument(ctx, hub, clientDocument)
	compiled.TUNWithheld = tunWithheld
	var mergeErr *clientMergeError
	if err == nil || !c.clientOptional || !errors.As(err, &mergeErr) {
		return compiled, err
	}
	compiled, serverErr := c.compileDocument(ctx, hub, nil)
	if serverErr != nil {
		return Compiled{}, serverErr
	}
	compiled.ClientLayerError = "client layer left out: " + mergeErr.Error()
	return compiled, nil
}

// loadClientDocument also reports why it turned the profile's TUN off, empty
// when it did not.
func (c *Compiler) loadClientDocument(ctx context.Context, override *clientprofile.Document) (*clientprofile.Document, string, error) {
	if override != nil {
		return override, "", nil
	}
	if c.client == nil {
		return nil, "", nil
	}
	document, err := c.client.ClientDocument(ctx)
	if err != nil {
		return nil, "", err
	}
	if !document.TUN {
		return &document, "", nil
	}
	if reason := c.tunBlocker(); reason != "" {
		document.TUN = false
		return &document, reason, nil
	}
	return &document, "", nil
}

// tunBlocker reports why the client TUN cannot come up now, empty when it
// can. The stored TUN switch was checked when it was turned on, not now: a
// foreign TUN that came up since (another Mihomo client) would fight ours
// over the host routes, and a Mihomo binary replaced since (an AppImage
// update) is a new inode without the setcap CAP_NET_ADMIN, so it cannot
// create the TUN and the whole Apply would time out and roll back. Either
// way the running document leaves the TUN off and the status says why.
func (c *Compiler) tunBlocker() string {
	if c.foreignTUNs != nil && len(c.foreignTUNs()) > 0 {
		return clientprofile.TUNReasonForeignTUN
	}
	if c.tunCapable != nil && !c.tunCapable() {
		return clientprofile.TUNReasonNoCapability
	}
	return ""
}

// clientProcessRule keeps the control plane's own dials (subscription
// downloads, probes) out of the profile's proxies (CLIENT_API §5).
const clientProcessRule = "PROCESS-NAME,hx-pxyd,DIRECT"

// clientTunnelRule keeps hxoad, which carries the desktop's remote
// workspace tunnel, out of the profile's proxies: a proxy switch or a dead
// node must never cut the tunnel an agent uses to repair this very machine.
// cloudflared gets no such rule: its direct connector binds the NIC's
// address, which the TUN's ip rules never route into the TUN, and its proxy
// connector reaches the edge the way the profile's rules say, as under
// Clash Verge.
const clientTunnelRule = "PROCESS-NAME,hxoad,DIRECT"

// clientManagedKeys are top-level keys the control plane owns in the client
// profile; a profile's value for them is dropped. The client overrides
// below set mode, ports, allow-lan and tun; log-level comes from system
// settings performance.log_level (#91).
var clientManagedKeys = map[string]struct{}{
	"external-controller": {}, "external-controller-tls": {}, "external-controller-unix": {},
	"external-controller-pipe": {}, "external-controller-cors": {}, "secret": {},
	"external-ui": {}, "external-ui-name": {}, "external-ui-url": {}, "external-doh-server": {},
	"tun": {}, "mode": {}, "mixed-port": {}, "port": {}, "socks-port": {}, "redir-port": {},
	"tproxy-port": {}, "allow-lan": {}, "bind-address": {}, "lan-allowed-ips": {},
	"lan-disallowed-ips": {}, "authentication": {}, "skip-auth-prefixes": {}, "interface-name": {},
	"proxies": {}, "proxy-groups": {}, "rules": {}, "sub-rules": {}, "listeners": {},
	"log-level": {},
}

// builtinPolicies are names Mihomo defines itself.
var builtinPolicies = map[string]struct{}{
	"DIRECT": {}, "REJECT": {}, "REJECT-DROP": {}, "PASS": {}, "COMPATIBLE": {},
}

type clientMerge struct {
	endpoints []Endpoint
	groups    []string
	// egressGroups are the control plane's groups GLOBAL offers whole
	egressGroups []string
	ruleSources  []string
	proxyCount   int
	tun          bool
	// bypassDomains are the TUN bypass domains, empty while TUN is off.
	bypassDomains []string
}

// mergeClientDocument merges the client profile into the control plane's
// document in place. The control plane's listeners, shared inbound, entry
// hub and their inbound-scoped rules stay; the profile adds its proxies,
// groups, providers and rules after them; a profile name that collides with
// a control plane name fails with name_conflict instead of shadowing it.
// Control plane rules that are not scoped to one of its own inbounds (server
// site rules, the server TUN rule, the reject catch-all, MATCH) only ever
// served the server TUN, which the profile replaces, so they are left out.
func mergeClientDocument(document map[string]any, client clientprofile.Document, hxEndpoints []Endpoint) (clientMerge, error) {
	profile := client.Config
	if profile == nil {
		profile = map[string]any{}
	}
	result := clientMerge{}
	owned := ownedNames(document)

	hxProxies, _ := document["proxies"].([]map[string]any)
	proxies := make([]any, 0, len(hxProxies))
	for _, proxy := range hxProxies {
		proxies = append(proxies, proxy)
	}
	for _, entry := range listOf(profile["proxies"]) {
		name := entryName(entry)
		if _, taken := owned[name]; taken {
			return clientMerge{}, clientprofile.NameConflict(fmt.Errorf("profile proxy %q uses a name hx-pxy owns", name))
		}
		proxies = append(proxies, entry)
		result.proxyCount++
	}
	hxGroups, _ := document["proxy-groups"].([]map[string]any)
	groups := make([]any, 0, len(hxGroups))
	for _, group := range hxGroups {
		groups = append(groups, group)
	}
	scope := profileIncludeScope(document, profile)
	for _, entry := range listOf(profile["proxy-groups"]) {
		name := entryName(entry)
		if _, taken := owned[name]; taken {
			return clientMerge{}, clientprofile.NameConflict(fmt.Errorf("profile group %q uses a name hx-pxy owns", name))
		}
		// include-all sees the profile's proxies only, never hx-pxy's own.
		limited, err := limitIncludeAll(entry, scope)
		if err != nil {
			return clientMerge{}, err
		}
		groups = append(groups, limited)
		result.groups = append(result.groups, name)
	}
	hxListeners, _ := document["listeners"].([]map[string]any)
	listeners := make([]any, 0, len(hxListeners))
	listenerNames := make(map[string]struct{}, len(hxListeners))
	for _, listener := range hxListeners {
		listeners = append(listeners, listener)
		listenerNames[entryName(listener)] = struct{}{}
	}
	for _, entry := range listOf(profile["listeners"]) {
		name := entryName(entry)
		if _, taken := listenerNames[name]; taken {
			return clientMerge{}, clientprofile.NameConflict(fmt.Errorf("profile listener %q uses a name hx-pxy owns", name))
		}
		listeners = append(listeners, entry)
	}
	subRules, err := mergeSubRules(document["sub-rules"], profile["sub-rules"])
	if err != nil {
		return clientMerge{}, err
	}
	for key, value := range profile {
		if _, managed := clientManagedKeys[key]; managed {
			continue
		}
		document[key] = value
	}
	result.egressGroups = egressGroupNames(hxGroups)
	if !profileDefinesGlobal(result.groups) {
		groups = append(groups, globalGroup(profile, result.groups, result.egressGroups))
	}
	document["proxies"] = proxies
	document["proxy-groups"] = groups
	document["listeners"] = listeners
	if len(subRules) > 0 {
		document["sub-rules"] = subRules
	}
	mergedRules, mergedSources := mergeClientRules(document["rules"], profile["rules"], client.RuleSources)
	if client.TUN {
		mergedRules, mergedSources = prependTUNBypassRules(mergedRules, mergedSources, client.TUNBypass.Domains)
		result.bypassDomains = client.TUNBypass.Domains
	}
	if mergedRules, mergedSources, err = addPCDNBlock(document, client, mergedRules, mergedSources); err != nil {
		return clientMerge{}, err
	}
	if mergedRules, mergedSources, err = addGoogleAIRoute(document, client, mergedRules, mergedSources); err != nil {
		return clientMerge{}, err
	}
	document["rules"], result.ruleSources = mergedRules, mergedSources
	if mode, _ := document["find-process-mode"].(string); mode != "always" {
		// The usage board names the app behind every connection (CLIENT_API §3.4.2); strict only looks
		// the process up when a PROCESS-NAME rule exists, so most profiles would show every app as 本机.
		document["find-process-mode"] = "always"
	}
	endpoints, err := applyClientOverrides(document, client, hxEndpoints)
	if err != nil {
		return clientMerge{}, err
	}
	if client.TUN {
		applyTUNBypass(document, client.TUNBypass)
	}
	if endpoints, err = addClientProbe(document, client, hxEndpoints, endpoints); err != nil {
		return clientMerge{}, err
	}
	if endpoints, err = addClientDiagnose(document, client, hxEndpoints, endpoints); err != nil {
		return clientMerge{}, err
	}
	if endpoints, err = addClientAudit(document, client, hxEndpoints, endpoints); err != nil {
		return clientMerge{}, err
	}
	rules, _ := document["rules"].([]string)
	if rules, result.ruleSources, endpoints, err = addFreshRules(document, profile, client, rules, result.ruleSources,
		hxEndpoints, endpoints); err != nil {
		return clientMerge{}, err
	}
	document["rules"] = rules
	result.ruleSources = applyStrictMode(document, client, result.ruleSources)
	result.endpoints = endpoints
	result.tun = client.TUN
	return result, nil
}

func ownedNames(document map[string]any) map[string]struct{} {
	owned := make(map[string]struct{})
	for name := range builtinPolicies {
		owned[name] = struct{}{}
	}
	proxies, _ := document["proxies"].([]map[string]any)
	groups, _ := document["proxy-groups"].([]map[string]any)
	for _, entry := range append(append([]map[string]any{}, proxies...), groups...) {
		owned[entryName(entry)] = struct{}{}
	}
	return owned
}

func mergeSubRules(hx, profile any) (map[string]any, error) {
	merged := make(map[string]any)
	if existing, ok := hx.(map[string]any); ok {
		for key, value := range existing {
			merged[key] = value
		}
	}
	if extra, ok := profile.(map[string]any); ok {
		for key, value := range extra {
			if _, taken := merged[key]; taken {
				return nil, clientprofile.NameConflict(fmt.Errorf("profile sub-rule %q uses a name hx-pxy owns", key))
			}
			merged[key] = value
		}
	}
	return merged, nil
}

/*
cloudflared 不再有直连进程规则, 隧道边缘按订阅的规则走
.agents/notes/implemented/bug-fix/2026-12-29-client-tunnel-edge-follows-profile.md
*/
func mergeClientRules(hx, profile any, profileSources []string) ([]string, []string) {
	hxRules, _ := hx.([]string)
	profileRules := listOf(profile)
	rules := make([]string, 0, 2+len(hxRules)+len(profileRules)+1)
	sources := make([]string, 0, cap(rules))
	rules = append(rules, clientProcessRule, clientTunnelRule)
	sources = append(sources, clientprofile.SourceClient, clientprofile.SourceClient)
	for _, rule := range hxRules {
		if inboundScoped(rule) {
			rules = append(rules, rule)
			sources = append(sources, clientprofile.SourceClient)
		}
	}
	for index, rule := range profileRules {
		rules = append(rules, strings.TrimSpace(fmt.Sprint(rule)))
		source := clientprofile.SourceProfile
		if len(profileSources) == len(profileRules) {
			source = profileSources[index]
		}
		sources = append(sources, source)
	}
	if last := rules[len(rules)-1]; !isTerminalRule(last) {
		rules = append(rules, "MATCH,DIRECT")
		sources = append(sources, clientprofile.SourceClient)
	}
	return rules, sources
}

// inboundScoped reports a control plane rule that only matches traffic of
// one of its own inbounds.
func inboundScoped(rule string) bool {
	return strings.HasPrefix(rule, "IN-NAME,") || strings.HasPrefix(rule, "AND,((IN-NAME,") ||
		strings.HasPrefix(rule, "SUB-RULE,(IN-NAME,")
}

func isTerminalRule(rule string) bool {
	head, _, _ := strings.Cut(rule, ",")
	head = strings.ToUpper(strings.TrimSpace(head))
	return head == "MATCH" || head == "FINAL"
}

// applyClientOverrides sets mode, ports, allow-lan and the TUN (CLIENT_API
// §5) and returns the client ports as endpoints so the manager checks them
// before and after apply like any listener.
func applyClientOverrides(document map[string]any, client clientprofile.Document, hxEndpoints []Endpoint) ([]Endpoint, error) {
	mode := client.Mode
	if !clientprofile.ValidMode(mode) {
		mode = clientprofile.ModeRule
	}
	document["mode"] = string(mode)
	document["allow-lan"] = client.AllowLAN
	bindAddress := "127.0.0.1"
	if client.AllowLAN {
		bindAddress = "0.0.0.0"
	}
	usedPorts := make(map[int]string, len(hxEndpoints))
	for _, endpoint := range hxEndpoints {
		usedPorts[endpoint.Port] = endpoint.Name
	}
	endpoints := make([]Endpoint, 0, 3)
	for _, port := range []struct {
		key, kind string
		value     int
	}{{"mixed-port", "mixed", client.Ports.Mixed}, {"socks-port", "socks", client.Ports.Socks}, {"port", "http", client.Ports.HTTP}} {
		if port.value <= 0 {
			continue
		}
		if port.value > 65535 {
			return nil, fmt.Errorf("client %s port %d is out of range", port.kind, port.value)
		}
		if other, taken := usedPorts[port.value]; taken {
			return nil, fmt.Errorf("client %s port %d is already used by %q", port.kind, port.value, other)
		}
		usedPorts[port.value] = "client " + port.kind
		document[port.key] = port.value
		endpoints = append(endpoints, Endpoint{
			ID: "client-" + port.kind, Name: "client " + port.kind, Kind: port.kind,
			BindAddress: bindAddress, Port: port.value,
		})
	}
	if !client.TUN {
		document["tun"] = map[string]any{"enable": false}
		return endpoints, nil
	}
	document["tun"] = clientTUNBlock(client.Config["tun"], clientRules(document))
	// TUN mode hijacks DNS, so the DNS module has to be on.
	if dns, ok := document["dns"].(map[string]any); ok {
		// A copy: the map may be the profile document's own.
		dns = maps.Clone(dns)
		dns["enable"] = true
		document["dns"] = dns
	} else {
		document["dns"] = map[string]any{"enable": true}
	}
	return endpoints, nil
}

func listOf(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case []map[string]any:
		converted := make([]any, 0, len(typed))
		for _, item := range typed {
			converted = append(converted, item)
		}
		return converted
	case []string:
		converted := make([]any, 0, len(typed))
		for _, item := range typed {
			converted = append(converted, item)
		}
		return converted
	}
	return nil
}

func entryName(entry any) string {
	if mapping, ok := entry.(map[string]any); ok {
		return strings.TrimSpace(fmt.Sprint(mapping["name"]))
	}
	return ""
}
