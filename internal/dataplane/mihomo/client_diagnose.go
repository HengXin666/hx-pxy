package mihomo

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// The controller calls behind the diagnosis (clientprofile/diagnose.go), over
// the control socket. Closing connections on a switch is switch_close.go.

// DNSQuery resolves host with Mihomo's own resolver (/dns/query, A and
// AAAA), the same lookup the TUN bypass keeper uses.
/*
切换节点后断开旧连接; 分阶段诊断慢在哪一段
.agents/notes/implemented/feature/2026-12-20-client-diagnose.md
*/
func (m *Manager) DNSQuery(ctx context.Context, host string) ([]string, error) {
	addrs, err := m.resolveBypassDomain(ctx, host)
	if err != nil {
		return nil, err
	}
	answers := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		answers = append(answers, addr.String())
	}
	return answers, nil
}

// ControllerPing is one GET /version round trip; it answers the version.
func (m *Manager) ControllerPing(ctx context.Context) (string, error) {
	var answer struct {
		Version string `json:"version"`
	}
	if _, err := m.controllerCall(ctx, http.MethodGet, "/version", url.Values{}, 2*time.Second, &answer); err != nil {
		return "", err
	}
	return answer.Version, nil
}
