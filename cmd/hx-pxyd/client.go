package main

import (
	"context"
	"log/slog"
	"net"
	"path/filepath"
	"strconv"
	"time"

	"github.com/HengXin666/hx-pxy/internal/api"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/config"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/proxylog"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
	"github.com/HengXin666/hx-pxy/internal/subscription"
	"github.com/HengXin666/hx-pxy/internal/sysproxy"
	"github.com/HengXin666/hx-pxy/internal/systemsettings"
)

// clientProfile is the HX_PXY_PROFILE=client wiring: the client profile
// service, its local token and the system proxy. Nil in the server profile.
// See .agents/notes/implemented/architecture/2026-12-19-client-profile-backend.md.
type clientProfile struct {
	service *clientprofile.Service
	token   string
}

func newClientProfile(cfg config.Config, database *store.Store, secretBox *secret.Box, logger *slog.Logger) (*clientProfile, error) {
	if !cfg.IsClient() {
		return nil, nil
	}
	token, err := clientprofile.EnsureToken(cfg.DataDirectory)
	if err != nil {
		return nil, err
	}
	options := []clientprofile.Option{
		clientprofile.WithFetcher(clientprofile.SubscriptionFetcher{Loader: subscription.NewDefaultSourceLoader()}),
		clientprofile.WithLogger(logger),
		clientprofile.WithStaticPorts(staticPorts(cfg, database)),
		clientprofile.WithGeoDataDirectory(filepath.Dir(cfg.RuntimeConfigPath)),
	}
	if proxyConfig, err := sysproxy.DefaultConfig(); err != nil {
		logger.Warn("system proxy unavailable", "component", "sysproxy", "error", err)
	} else if proxy, err := sysproxy.New(proxyConfig); err != nil {
		logger.Warn("system proxy unavailable", "component", "sysproxy", "error", err)
	} else {
		options = append(options, clientprofile.WithSystemProxy(proxy))
	}
	service, err := clientprofile.NewService(database, secretBox, options...)
	if err != nil {
		return nil, err
	}
	logger.Info("client profile enabled", "component", "clientprofile")
	return &clientProfile{service: service, token: token}, nil
}

// managerOption merges the client document into every compile.
func (c *clientProfile) managerOption() mihomo.ManagerOption {
	if c == nil {
		return nil
	}
	return mihomo.WithClientSource(c.service)
}

// start attaches the data plane and reconciles the system proxy with the
// stored switch (restoring a record a crash left behind).
func (c *clientProfile) start(ctx context.Context, manager *mihomo.Manager, logger *slog.Logger) {
	if c == nil {
		return
	}
	c.service.AttachDataplane(manager)
	if err := c.service.Startup(ctx); err != nil {
		logger.Error("system proxy reconcile at startup failed", "component", "sysproxy", "error", err)
	}
}

// stop restores the desktop proxy on a graceful exit.
func (c *clientProfile) stop(logger *slog.Logger) {
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.service.Shutdown(ctx); err != nil {
		logger.Error("restore system proxy at shutdown failed", "component", "sysproxy", "error", err)
	}
}

func (c *clientProfile) apiOptions(logs *proxylog.Service) []api.Option {
	if c == nil {
		return nil
	}
	return []api.Option{api.WithClient(c.service, c.token), api.WithClientLogs(logs)}
}

// backgroundTask is the remote profile auto update; nil in the server profile.
func (c *clientProfile) backgroundTask() func(context.Context) error {
	if c == nil {
		return nil
	}
	return c.service.RunAutoUpdate
}

// staticPorts reports the shared inbound and unified entry ports for
// /status; both are the control plane's own and unchanged by the client.
func staticPorts(cfg config.Config, database *store.Store) clientprofile.StaticPorts {
	entryPort := 0
	if _, portText, err := net.SplitHostPort(cfg.EntryListen); err == nil {
		entryPort, _ = strconv.Atoi(portText)
	}
	return func(ctx context.Context) (int, int) {
		settings, err := systemsettings.Load(ctx, database)
		if err != nil || settings.SharedInbound.Mode != systemsettings.SharedInboundShared {
			return 0, entryPort
		}
		return settings.SharedInbound.MixedPort, entryPort
	}
}
