package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/HengXin666/hx-pxy/internal/api"
	"github.com/HengXin666/hx-pxy/internal/checkup"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/envrepair"
	"github.com/HengXin666/hx-pxy/internal/subscription"
)

// checkupProfiles is what the checkup's direct repairs need of the client
// layer (*clientprofile.Service).
type checkupProfiles interface {
	ListProfiles(context.Context) (clientprofile.ProfileList, error)
	ActivateProfile(context.Context, string, *uint64) error
	RefreshProfile(context.Context, string, *uint64) (clientprofile.ProfileView, error)
}

// checkupSources is the server subscriptions (*subscription.Service).
type checkupSources interface {
	checkup.Subscriptions
	Refresh(context.Context, string) (subscription.RefreshResult, error)
}

// checkupSourceLimit bounds the subscriptions one refresh_sources visits.
const checkupSourceLimit = 500

// checkupOption serves the one-click checkup (CLIENT_API §3.10) on a daemon
// with the client layer; nil without it. apply_config and refresh_sources
// run here; the system-level findings (a dead system proxy, leftover ip
// rules, a stale Mihomo) are offered as open_envfix, which the client turns
// into the environment repair preview (§3.9) when that is served.
/*
一键诊断: 逐层查链路, 红灯给原因与修复建议
.agents/notes/implemented/feature/2026-12-29-checkup-chain.md
*/
func checkupOption(client *clientProfile, manager *mihomo.Manager, subscriptions checkupSources, listeners checkupListeners, profile string) []api.Option {
	if client == nil {
		return nil
	}
	sources := checkup.Sources{
		Daemon:        checkup.DaemonFacts{Version: version, Profile: profile},
		Client:        client.service,
		Dataplane:     manager,
		Subscriptions: subscriptions,
		Pins:          pinFacts{listeners: listeners},
	}
	if client.envProxies != nil {
		sources.Proxies = proxyBackends{reader: client.envProxies}
	}
	service := checkup.NewService(sources)
	registerCheckupRepairs(service.Repairs(), client.service, subscriptions, client.envRepairServed)
	registerTriageRepairs(service.Repairs(), client.service)
	registerPinRepairs(service.Repairs(), listeners)
	return []api.Option{api.WithCheckup(service), api.WithListenerRepin(listeners)}
}

func registerCheckupRepairs(registry *checkup.Registry, profiles checkupProfiles, sources checkupSources, envRepair bool) {
	registry.Register(checkup.ActionApplyConfig, func(ctx context.Context) error { return reapplyActiveProfile(ctx, profiles) })
	registry.Register(checkup.ActionRefreshSources, func(ctx context.Context) error { return refreshFailingSources(ctx, profiles, sources) })
	if envRepair {
		registry.Offer(checkup.ActionOpenEnvFix)
	}
}

// reapplyActiveProfile compiles and applies the active profile again, the
// same path as choosing it in 配置.
func reapplyActiveProfile(ctx context.Context, profiles checkupProfiles) error {
	list, err := profiles.ListProfiles(ctx)
	if err != nil {
		return err
	}
	if list.Active == "" {
		return errors.New("没有当前配置, 先在「配置」里选一个")
	}
	return profiles.ActivateProfile(ctx, list.Active, nil)
}

// refreshFailingSources refreshes every remote profile and enabled server
// subscription whose last refresh failed; a failure keeps the last snapshot.
func refreshFailingSources(ctx context.Context, profiles checkupProfiles, sources checkupSources) error {
	var failures []error
	list, err := profiles.ListProfiles(ctx)
	if err != nil {
		return err
	}
	for _, item := range list.Items {
		if item.Type != string(clientprofile.ProfileRemote) || item.LastError == "" {
			continue
		}
		if _, err := profiles.RefreshProfile(ctx, item.ID, nil); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", item.Name, err))
		}
	}
	if sources != nil {
		items, err := sources.List(ctx, checkupSourceLimit, 0)
		if err != nil {
			return errors.Join(append(failures, err)...)
		}
		for _, item := range items {
			if !item.Enabled || item.LastFailure == nil || item.ConsecutiveFailures == 0 {
				continue
			}
			if _, err := sources.Refresh(ctx, item.ID); err != nil {
				failures = append(failures, fmt.Errorf("%s: %w", item.Name, err))
			}
		}
	}
	return errors.Join(failures...)
}

// proxyBackends gives the checkup the system proxy backends envrepair reads.
type proxyBackends struct{ reader envrepair.ProxyReader }

/*
体检与修复环境逐个后端查系统代理死端口
.agents/notes/implemented/feature/2026-12-30-proxy-stale-check.md
*/
func (p proxyBackends) ProxyBackends(ctx context.Context) ([]checkup.ProxyBackendFact, error) {
	states := envrepair.ProxyStates(p.reader.ProxyFacts(ctx))
	facts := make([]checkup.ProxyBackendFact, 0, len(states))
	for _, state := range states {
		owner := state.Owner
		if owner == envrepair.OwnerUnknown {
			owner = ""
		}
		facts = append(facts, checkup.ProxyBackendFact{Name: state.Backend, Label: state.Label, Reader: state.Reader, Mode: state.Mode,
			Host: state.Host, Port: state.Port, Listening: state.Listening, Owner: owner, Manual: state.Manual})
	}
	return facts, nil
}
