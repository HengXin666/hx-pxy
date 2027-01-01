package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// This file implements clientprofile.Dataplane: the client API reaches the
// running Mihomo only through these methods, over the control socket.

var _ clientprofile.Dataplane = (*Manager)(nil)

// WithClientSource merges the desktop profile into every compiled document.
/*
客户端形态后端: Clash profile 合并进 hx-pxy 自己的数据面文档
.agents/notes/implemented/architecture/2026-12-19-client-profile-backend.md
.agents/notes/implemented/feature/2026-12-19-client-topology.md
*/
func WithClientSource(source ClientSource) ManagerOption {
	return func(manager *Manager) error {
		manager.compiler.SetClientSource(source)
		return nil
	}
}

// WithClientLayerOptional keeps the server document applied when the client
// layer cannot merge (server profile with HX_PXY_CLIENT_LAYER=1).
func WithClientLayerOptional() ManagerOption {
	return func(manager *Manager) error {
		manager.compiler.SetClientOptional(true)
		return nil
	}
}

// recordClientLayerLocked publishes why the optional client layer is out of
// the running document, logging each change once.
func (m *Manager) recordClientLayerLocked(reason string) {
	if reason == m.status.ClientLayerError {
		return
	}
	m.status.ClientLayerError = reason
	if reason != "" {
		m.logger.Error("client layer left out of the data plane; server listeners keep running",
			"component", "dataplane", "error", reason)
	} else {
		m.logger.Info("client layer merged into the data plane again", "component", "dataplane")
	}
}

// ApplyClient is Apply with a missing binary reported as the client
// service's ErrDataplaneUnavailable.
func (m *Manager) ApplyClient(ctx context.Context) error {
	err := m.Apply(ctx)
	if errors.Is(err, ErrUnavailable) {
		return fmt.Errorf("%w: %v", clientprofile.ErrDataplaneUnavailable, err)
	}
	return err
}

// ValidateClient compiles the merged document for a candidate client
// document, moves or leaves out the ports other processes hold as Apply
// would, and runs `mihomo -t` on it when
// the binary is installed. Nothing is published.
func (m *Manager) ValidateClient(ctx context.Context, document clientprofile.Document) error {
	m.mu.Lock()
	defer m.unlock()
	compiled, err := m.compiler.compileWith(ctx, m.compiler.entryHub, &document)
	if err != nil {
		return err
	}
	// A taken port moves or is left out at Apply instead of failing it, so
	// it does not reject the document here either; the check runs on what
	// Apply would publish.
	if compiled, _, err = m.degradeTakenPortsLocked(compiled); err != nil {
		return err
	}
	if !m.available {
		return nil
	}
	if err := os.MkdirAll(m.runtimeDir, 0o700); err != nil {
		return fmt.Errorf("create mihomo runtime directory: %w", err)
	}
	path := m.activePath + ".client-check"
	if err := writeFileAtomic(path, compiled.YAML, 0o600); err != nil {
		return fmt.Errorf("write client check config: %w", err)
	}
	defer os.Remove(path)
	checkContext, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	command := exec.CommandContext(checkContext, m.binary, "-t", "-d", m.runtimeDir, "-f", path)
	command.Env = m.commandEnvironment()
	output, err := command.CombinedOutput()
	if err != nil {
		return fmt.Errorf("mihomo rejected the configuration: %s", validationSummary(output))
	}
	return nil
}

// validationSummary is the line of `mihomo -t` output that names the
// problem, bounded so an error body never carries the document.
func validationSummary(output []byte) string {
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	summary, last := "", ""
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		last = line
		lower := strings.ToLower(line)
		if strings.Contains(lower, "level=error") || strings.Contains(lower, "level=fatal") ||
			strings.Contains(lower, "test failed") || strings.Contains(lower, " error") {
			summary = line
		}
	}
	if summary == "" {
		summary = last
	}
	if len(summary) > 400 {
		summary = summary[:400]
	}
	if summary == "" {
		summary = "validation failed"
	}
	return summary
}

func (m *Manager) ClientStatus() clientprofile.DataplaneStatus {
	status := m.Status()
	lastError := status.LastError
	if lastError == "" {
		// The server document runs, but without the client layer.
		lastError = status.ClientLayerError
	}
	return clientprofile.DataplaneStatus{Running: status.Running, Version: status.Version, LastApplyError: lastError,
		Coexist: status.Coexist.Reason, TUN: m.tunFact(), Ports: boundClientPorts(status)}
}

// boundClientPorts reads the client ports off the endpoints the running
// document serves, which are the moved ones after a port conflict
// (ports.go degradeTakenPorts), not the configured ones.
func boundClientPorts(status Status) clientprofile.DataplanePorts {
	if !status.Running {
		return clientprofile.DataplanePorts{}
	}
	ports := clientprofile.DataplanePorts{Known: true}
	for _, endpoint := range status.ActiveListeners {
		switch endpoint.ID {
		case "client-mixed":
			ports.Mixed = endpoint.Port
		case "client-socks":
			ports.Socks = endpoint.Port
		case "client-http":
			ports.HTTP = endpoint.Port
		}
	}
	return ports
}

// controllerCall sends one request to the running data plane's controller
// and decodes a JSON answer into out when out is not nil.
func (m *Manager) controllerCall(ctx context.Context, method, path string, query url.Values, timeout time.Duration, out any) (int, error) {
	socketPath, socketErr := m.runningSocket()
	if socketErr != nil {
		return 0, socketErr
	}
	client := m.controllerClient(socketPath, timeout)
	target := "http://unix" + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	request, err := http.NewRequestWithContext(ctx, method, target, nil)
	if err != nil {
		return 0, fmt.Errorf("create Mihomo controller request: %w", err)
	}
	response, err := client.Do(request)
	if err != nil {
		if strings.Contains(err.Error(), "dial unix") {
			return 0, fmt.Errorf("%w: control socket unreachable", ErrNotRunning)
		}
		return 0, fmt.Errorf("Mihomo controller request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return response.StatusCode, fmt.Errorf("Mihomo controller returned status %d: %s", response.StatusCode, controllerMessage(response.Body))
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 1<<20))
		return response.StatusCode, nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 32<<20)).Decode(out); err != nil {
		return response.StatusCode, fmt.Errorf("decode Mihomo controller answer: %w", err)
	}
	return response.StatusCode, nil
}

type controllerProxy struct {
	Name    string   `json:"name"`
	Type    string   `json:"type"`
	UDP     bool     `json:"udp"`
	Alive   *bool    `json:"alive"`
	Now     string   `json:"now"`
	All     []string `json:"all"`
	Hidden  bool     `json:"hidden"`
	Icon    string   `json:"icon"`
	History []struct {
		Delay int    `json:"delay"`
		Time  string `json:"time"` // parsed only for the last sample: seven thousand nodes times ten samples
	} `json:"history"`
}

// ClientProxies is Mihomo's `GET /proxies` answer as the client reads it.
type ClientProxies struct {
	Proxies map[string]controllerProxy `json:"proxies"`
}

// ClientGroups returns the profile's groups in document order, then GLOBAL,
// with each member's type and last measured delay.
func (m *Manager) ClientGroups(ctx context.Context) ([]clientprofile.Group, error) {
	var payload ClientProxies
	if _, err := m.controllerCall(ctx, http.MethodGet, "/proxies", nil, 5*time.Second, &payload); err != nil {
		return nil, err
	}
	view, _ := m.currentView()
	return annotateMembers(payload.Groups(view.clientGroups), view.clientGroups, view.egressGroups), nil
}

// ClientGroupNow answers the member one of the groups ClientGroups lists has
// selected, reading only that group: a switch checks its group without
// decoding every proxy of a 7000-node profile (#193).
func (m *Manager) ClientGroupNow(ctx context.Context, group string) (string, error) {
	if view, _ := m.currentView(); group != "GLOBAL" && !slices.Contains(view.clientGroups, group) {
		return "", clientprofile.ErrNotFound
	}
	var detail controllerProxy
	status, err := m.controllerCall(ctx, http.MethodGet, "/proxies/"+url.PathEscape(group), nil, 5*time.Second, &detail)
	if status == http.StatusNotFound {
		return "", clientprofile.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return detail.Now, nil
}

// Groups lists profileGroups, then GLOBAL, the way ClientGroups answers.
func (p ClientProxies) Groups(profileGroups []string) []clientprofile.Group {
	order := append(append([]string(nil), profileGroups...), "GLOBAL")
	groups := make([]clientprofile.Group, 0, len(order))
	for _, name := range order {
		proxy, exists := p.Proxies[name]
		if !exists {
			continue
		}
		group := clientprofile.Group{Name: name, Type: clientGroupType(proxy.Type), Now: proxy.Now, Hidden: proxy.Hidden, Icon: proxy.Icon, All: []clientprofile.GroupMember{}}
		for _, memberName := range proxy.All {
			if clientprofile.HiddenGroup(memberName) {
				continue // hidden groups of hx-pxy (compiler_client_probe.go, compiler_client_fresh.go) are no choice for the user
			}
			member := clientprofile.GroupMember{Name: memberName, Alive: true}
			if detail, known := p.Proxies[memberName]; known {
				member.Type = strings.ToLower(detail.Type)
				member.UDP = detail.UDP
				if detail.Alive != nil {
					member.Alive = *detail.Alive
				}
				if count := len(detail.History); count > 0 {
					member.Delay = detail.History[count-1].Delay
					if at, err := time.Parse(time.RFC3339Nano, detail.History[count-1].Time); err == nil {
						member.Tested = at.Unix()
					}
				}
			}
			group.All = append(group.All, member)
		}
		groups = append(groups, group)
	}
	return groups
}

// clientGroupType spells Mihomo's runtime group types (Selector, URLTest,
// ...) the way the configuration and CLIENT_API §3.3 do (select, url-test).
func clientGroupType(runtime string) string {
	switch strings.ToLower(runtime) {
	case "selector":
		return "select"
	case "urltest":
		return "url-test"
	case "loadbalance":
		return "load-balance"
	}
	return strings.ToLower(runtime)
}

// GroupDelay tests every member of a group; a member without an answer
// timed out and reads 0.
func (m *Manager) GroupDelay(ctx context.Context, group, testURL string, timeout time.Duration) (map[string]int, error) {
	var detail controllerProxy
	status, err := m.controllerCall(ctx, http.MethodGet, "/proxies/"+url.PathEscape(group), nil, 5*time.Second, &detail)
	if status == http.StatusNotFound {
		return nil, clientprofile.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	result := make(map[string]int, len(detail.All))
	for _, member := range detail.All {
		result[member] = 0
	}
	var measured map[string]int
	query := url.Values{"url": {testURL}, "timeout": {strconv.FormatInt(timeout.Milliseconds(), 10)}}
	if _, err := m.controllerCall(ctx, http.MethodGet, "/group/"+url.PathEscape(group)+"/delay", query, timeout+5*time.Second, &measured); err != nil {
		// Mihomo answers 504 when every member timed out.
		return result, nil
	}
	for name, delay := range measured {
		result[name] = delay
	}
	return result, nil
}

// ProxyDelay tests one proxy; a timeout reads 0.
func (m *Manager) ProxyDelay(ctx context.Context, proxy, testURL string, timeout time.Duration) (int, error) {
	var result DelayResult
	query := url.Values{"url": {testURL}, "timeout": {strconv.FormatInt(timeout.Milliseconds(), 10)}}
	status, err := m.controllerCall(ctx, http.MethodGet, "/proxies/"+url.PathEscape(proxy)+"/delay", query, timeout+time.Second, &result)
	if status == http.StatusNotFound {
		return 0, clientprofile.ErrNotFound
	}
	if err != nil {
		if errors.Is(err, ErrNotRunning) {
			return 0, err
		}
		return 0, nil
	}
	return result.Delay, nil
}

type controllerConnections struct {
	UploadTotal   int64 `json:"uploadTotal"`
	DownloadTotal int64 `json:"downloadTotal"`
	Connections   []struct {
		ID          string    `json:"id"`
		Upload      int64     `json:"upload"`
		Download    int64     `json:"download"`
		Start       time.Time `json:"start"`
		Chains      []string  `json:"chains"`
		Rule        string    `json:"rule"`
		RulePayload string    `json:"rulePayload"`
		Metadata    struct {
			Network         string `json:"network"`
			SourceIP        string `json:"sourceIP"`
			SourcePort      string `json:"sourcePort"`
			DestinationIP   string `json:"destinationIP"`
			DestinationPort string `json:"destinationPort"`
			Host            string `json:"host"`
			Process         string `json:"process"`
			ProcessPath     string `json:"processPath"`
			InboundUser     string `json:"inboundUser"`
			Type            string `json:"type"`
			InboundName     string `json:"inboundName"`
			InboundPort     string `json:"inboundPort"`
		} `json:"metadata"`
	} `json:"connections"`
}

/*
连接带上 processPath 与 inboundUser, 用量页据此识别使用者
.agents/notes/implemented/feature/2026-12-29-client-usage-ledger.md
*/
func (m *Manager) Connections(ctx context.Context) (clientprofile.ConnectionsSnapshot, error) {
	var payload controllerConnections
	if _, err := m.controllerCall(ctx, http.MethodGet, "/connections", nil, 4*time.Second, &payload); err != nil {
		return clientprofile.ConnectionsSnapshot{}, err
	}
	snapshot := clientprofile.ConnectionsSnapshot{
		UploadTotal: payload.UploadTotal, DownloadTotal: payload.DownloadTotal,
		Items: make([]clientprofile.Connection, 0, len(payload.Connections)),
	}
	for _, item := range payload.Connections {
		inboundPort, _ := strconv.Atoi(item.Metadata.InboundPort) // Mihomo sends ports as strings
		destination := item.Metadata.DestinationIP
		if item.Metadata.DestinationPort != "" {
			destination = destination + ":" + item.Metadata.DestinationPort
			if strings.Contains(item.Metadata.DestinationIP, ":") {
				destination = "[" + item.Metadata.DestinationIP + "]:" + item.Metadata.DestinationPort
			}
		}
		snapshot.Items = append(snapshot.Items, clientprofile.Connection{
			ID: item.ID, Host: item.Metadata.Host, Destination: destination, Network: item.Metadata.Network,
			Process: item.Metadata.Process, ProcessPath: item.Metadata.ProcessPath, Rule: item.Rule, RulePayload: item.RulePayload,
			Chains: append([]string{}, item.Chains...), Upload: item.Upload, Download: item.Download, Start: item.Start,
			Inbound: item.Metadata.InboundName, InboundUser: item.Metadata.InboundUser, InboundType: item.Metadata.Type, InboundPort: inboundPort,
			Source: hostPort(item.Metadata.SourceIP, item.Metadata.SourcePort),
		})
	}
	return snapshot, nil
}

// hostPort joins an address and port the way the 连接 page shows them; either may be missing.
func hostPort(ip, port string) string {
	switch {
	case ip == "":
		return ""
	case port == "" || port == "0":
		return ip
	default:
		return net.JoinHostPort(ip, port)
	}
}

func (m *Manager) CloseConnection(ctx context.Context, id string) error {
	status, err := m.controllerCall(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil, 5*time.Second, nil)
	if status == http.StatusNotFound {
		return clientprofile.ErrNotFound
	}
	return err
}

func (m *Manager) CloseConnections(ctx context.Context) error {
	_, err := m.controllerCall(ctx, http.MethodDelete, "/connections", nil, 5*time.Second, nil)
	return err
}

// ClientRules lists the running rules; the source of each comes from the
// compiled document when the controller's list lines up with it.
func (m *Manager) ClientRules(ctx context.Context) ([]clientprofile.Rule, error) {
	var payload struct {
		Rules []struct {
			Type    string `json:"type"`
			Payload string `json:"payload"`
			Proxy   string `json:"proxy"`
		} `json:"rules"`
	}
	if _, err := m.controllerCall(ctx, http.MethodGet, "/rules", nil, 5*time.Second, &payload); err != nil {
		return nil, err
	}
	view, _ := m.currentView()
	sources := append([]string(nil), view.clientRuleSources...)
	rules := make([]clientprofile.Rule, 0, len(payload.Rules))
	for index, rule := range payload.Rules {
		source := ""
		if len(sources) == len(payload.Rules) {
			source = sources[index]
		}
		rules = append(rules, clientprofile.Rule{Type: rule.Type, Payload: rule.Payload, Proxy: rule.Proxy, Source: source})
	}
	return rules, nil
}

// ListenerInboundName is the inbound name Mihomo reports for the connections of an hx-pxy listener.
func ListenerInboundName(listenerID string) string { return listenerConfigName(listenerID) }
