package mihomo

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// The per-connection log lines the diagnosis reads (clientprofile/
// diagnose_log.go). Mihomo's tunnel (tunnel/tunnel.go, logMetadata and
// logMetadataErr) writes one of these per connection:
//
//	[TCP] 127.0.0.1:54321(hx-pxyd) --> host.example.com:443 match DomainSuffix(example.com) using IOA-VM
//	[TCP] 127.0.0.1:54321 --> a.example:443 match RuleSet(proxy) using 节点选择[hk01]
//	[TCP] 127.0.0.1:54321 --> a.example:443 using GLOBAL
//	[TCP] 127.0.0.1:54321 --> a.example:443 doesn't match any rule using DIRECT
//	[TCP] dial IOA-VM (match DomainSuffix/example.com) 127.0.0.1:54321(hx-pxyd) --> host.example.com:443 error: EOF
//	[TCP] dial DIRECT 127.0.0.1:54321 --> a.example:443 error: connect: connection refused
//
// The match line comes only after the dial succeeded, so a dead exit leaves
// only dial lines (one per retry). The source is SourceDetail: the address,
// then `(process, uid=N)` when known, or `Mihomo` for its own connections.

// sourceDetailPattern is SourceDetail at the end of the text before `-->`.
var sourceDetailPattern = regexp.MustCompile(`(?:^| )((?:\[[0-9A-Fa-f:.%]+\]|\d{1,3}(?:\.\d{1,3}){3}):\d+(?:\(.*\))?|Mihomo)$`)

// OpenConnectionLog follows the controller's log at info (warnings carry
// the dial errors, info the matches) and answers only connection lines.
func (m *Manager) OpenConnectionLog(ctx context.Context) (clientprofile.ConnectionLogReader, error) {
	connection, transport, err := m.dialLogSocket(ctx, "info")
	if err != nil {
		return nil, err
	}
	return &connectionLogReader{connection: connection, transport: transport}, nil
}

type connectionLogReader struct {
	connection *websocket.Conn
	transport  *http.Transport
	closeOnce  sync.Once
}

func (r *connectionLogReader) Next(ctx context.Context) (clientprofile.ConnectionLogEntry, error) {
	for {
		messageType, payload, err := r.connection.Read(ctx)
		if err != nil {
			return clientprofile.ConnectionLogEntry{}, err
		}
		if messageType != websocket.MessageText {
			continue
		}
		var raw mihomoLogPayload
		if err := json.Unmarshal(payload, &raw); err != nil {
			return clientprofile.ConnectionLogEntry{}, fmt.Errorf("decode Mihomo log event: %w", err)
		}
		if entry, ok := parseConnectionLogLine(raw.Payload); ok {
			return entry, nil
		}
	}
}

func (r *connectionLogReader) Close() error {
	var closeErr error
	r.closeOnce.Do(func() {
		closeErr = r.connection.CloseNow()
		r.transport.CloseIdleConnections()
	})
	return closeErr
}

// parseConnectionLogLine reads one match or dial-error line; anything else
// is not a connection line.
func parseConnectionLogLine(line string) (clientprofile.ConnectionLogEntry, bool) {
	line = strings.TrimSpace(line)
	var entry clientprofile.ConnectionLogEntry
	switch {
	case strings.HasPrefix(line, "[TCP] "):
		entry.Network = "TCP"
	case strings.HasPrefix(line, "[UDP] "):
		entry.Network = "UDP"
	default:
		return entry, false
	}
	line = line[len("[TCP] "):]
	left, right, found := strings.Cut(line, " --> ")
	if !found {
		return entry, false
	}
	if rest, isDial := strings.CutPrefix(left, "dial "); isDial {
		return parseDialLine(entry, rest, right)
	}
	if match := sourceDetailPattern.FindStringSubmatchIndex(left); match == nil || match[2] != 0 {
		return entry, false
	}
	entry.Source = sourceAddress(left)
	destination, route, found := strings.Cut(right, " ")
	if !found {
		return entry, false
	}
	entry.Destination = destination
	switch {
	case strings.HasPrefix(route, "match "):
		rule, chain, found := cutLast(route[len("match "):], " using ")
		if !found {
			return entry, false
		}
		entry.Rule, entry.RulePayload = splitRuleText(rule)
		entry.Chains = parseChainText(chain)
	case strings.HasPrefix(route, "doesn't match any rule using "):
		entry.Chains = parseChainText(route[len("doesn't match any rule using "):])
	case strings.HasPrefix(route, "using "):
		entry.Chains = parseChainText(route[len("using "):])
	default:
		return entry, false
	}
	return entry, len(entry.Chains) > 0
}

// parseDialLine reads `PROXY [(match TYPE/PAYLOAD)] SOURCE` and
// `DESTINATION error: TEXT`.
func parseDialLine(entry clientprofile.ConnectionLogEntry, left, right string) (clientprofile.ConnectionLogEntry, bool) {
	destination, text, found := strings.Cut(right, " error: ")
	if !found || strings.Contains(destination, " ") {
		return entry, false
	}
	entry.Destination, entry.Error = destination, strings.TrimSpace(text)
	match := sourceDetailPattern.FindStringSubmatchIndex(left)
	if match == nil {
		return entry, false
	}
	entry.Source = sourceAddress(left[match[2]:match[3]])
	head := strings.TrimSpace(left[:match[2]])
	proxy := head
	if index := strings.Index(head, " (match "); index >= 0 && strings.HasSuffix(head, ")") {
		proxy = head[:index]
		rule := head[index+len(" (match ") : len(head)-1]
		entry.Rule, entry.RulePayload, _ = strings.Cut(rule, "/")
	}
	if proxy == "" {
		return entry, false
	}
	entry.Chains = []string{proxy}
	return entry, true
}

// sourceAddress drops SourceDetail's `(process, uid)`.
func sourceAddress(detail string) string {
	if index := strings.Index(detail, "("); index > 0 {
		return detail[:index]
	}
	return detail
}

// splitRuleText reads `TYPE(PAYLOAD)` or a bare `TYPE` (MATCH).
func splitRuleText(text string) (string, string) {
	index := strings.Index(text, "(")
	if index <= 0 || !strings.HasSuffix(text, ")") {
		return text, ""
	}
	return text[:index], text[index+1 : len(text)-1]
}

// parseChainText reads Chain.String(): `LAST[FIRST]` for a chain through a
// group (the rule's target, then the exit) or a single name. The answer is
// in Mihomo's order, chains[0] the exit; groups in between are not logged.
func parseChainText(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if strings.HasSuffix(text, "]") {
		for index := 1; index < len(text)-1; index++ {
			if text[index] != '[' {
				continue
			}
			inner := text[index+1 : len(text)-1]
			if inner != "" && strings.Count(inner, "[") == strings.Count(inner, "]") {
				return []string{inner, text[:index]}
			}
		}
	}
	return []string{text}
}

// cutLast is strings.Cut at the last separator.
func cutLast(text, separator string) (string, string, bool) {
	index := strings.LastIndex(text, separator)
	if index < 0 {
		return text, "", false
	}
	return text[:index], text[index+len(separator):], true
}

var _ clientprofile.ConnectionLogReader = (*connectionLogReader)(nil)
