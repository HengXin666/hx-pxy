package mihomo

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Rule providers of the client profile (GET /rule-providers, CLIENT_API §3.4),
// read from the running data plane over the control socket.

type controllerRuleProvider struct {
	Name        string `json:"name"`
	Behavior    string `json:"behavior"`
	Format      string `json:"format"`
	VehicleType string `json:"vehicleType"`
	RuleCount   int    `json:"ruleCount"`
	UpdatedAt   string `json:"updatedAt"`
}

// providerUpdatedAt normalizes Mihomo's timestamp to RFC 3339; a zero time
// (never downloaded) is empty and an unknown layout is passed through.
/*
客户端的真延迟, 优选, 网速测试走一个隐藏的测试入口; 规则表由后端折叠
.agents/notes/implemented/feature/2026-12-19-client-tests-and-rule-groups.md
*/
func providerUpdatedAt(raw string) string {
	parsed, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	if parsed.IsZero() || parsed.Year() <= 1 {
		return ""
	}
	return parsed.UTC().Format(time.RFC3339)
}

// RuleProviders lists the rule providers by name.
func (m *Manager) RuleProviders(ctx context.Context) ([]clientprofile.RuleProvider, error) {
	var payload struct {
		Providers map[string]controllerRuleProvider `json:"providers"`
	}
	if _, err := m.controllerCall(ctx, http.MethodGet, "/providers/rules", nil, 5*time.Second, &payload); err != nil {
		return nil, err
	}
	providers := make([]clientprofile.RuleProvider, 0, len(payload.Providers))
	for key, provider := range payload.Providers {
		name := provider.Name
		if name == "" {
			name = key
		}
		providers = append(providers, clientprofile.RuleProvider{
			Name: name, Behavior: provider.Behavior, Format: provider.Format, VehicleType: provider.VehicleType,
			RuleCount: provider.RuleCount, UpdatedAt: providerUpdatedAt(provider.UpdatedAt),
		})
	}
	sort.Slice(providers, func(i, j int) bool { return providers[i].Name < providers[j].Name })
	return providers, nil
}

// RefreshRuleProvider asks the data plane to download one provider again.
func (m *Manager) RefreshRuleProvider(ctx context.Context, name string) error {
	status, err := m.controllerCall(ctx, http.MethodPut, "/providers/rules/"+url.PathEscape(name), nil, 60*time.Second, nil)
	if status == http.StatusNotFound {
		return clientprofile.ErrNotFound
	}
	return err
}
