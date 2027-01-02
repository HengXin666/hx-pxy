package main

import (
	"context"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/HengXin666/hx-pxy/internal/api"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/config"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/envrepair"
	"github.com/HengXin666/hx-pxy/internal/portforward"
	"github.com/HengXin666/hx-pxy/internal/proxylog"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
	"github.com/HengXin666/hx-pxy/internal/subscription"
	"github.com/HengXin666/hx-pxy/internal/sysproxy"
	"github.com/HengXin666/hx-pxy/internal/systemsettings"
)

// clientProfile is the client layer wiring: the client profile service, its
// local token and the system proxy. It runs in the client profile and in a
// server profile with HX_PXY_CLIENT_LAYER=1 (docs/CLIENT_UNIFY.md), where the
// layer is optional: a merge failure leaves it out instead of stopping the
// server's listeners. Nil when the daemon has no client layer.
type clientProfile struct {
	service   *clientprofile.Service
	token     string
	tokenFile string
	optional  bool
	follower  *servingFollower
	// forwards supervises the SSH port forwards (CLIENT_API §3.8).
	forwards *portforward.Service
	// envRepair is what /client/envfix needs (envfix.go).
	envRepair envRepairWiring
	// envRepairServed: apiOptions registered /client/envfix, so the checkup offers open_envfix.
	envRepairServed bool
	// envProxies reads the system proxy backends for the checkup; nil off Linux.
	envProxies envrepair.ProxyReader
}

/*
桌面守护进程 = 19090 上的 server 形态 hx-pxyd 加客户端层
.agents/notes/implemented/architecture/2026-12-19-client-layer-on-server.md
.agents/notes/implemented/architecture/2026-12-19-client-profile-backend.md
.agents/notes/proposed/architecture/2026-12-19-client-unify.md
*/
func newClientProfile(cfg config.Config, database *store.Store, secretBox *secret.Box, logger *slog.Logger) (*clientProfile, error) {
	if !cfg.HasClientLayer() {
		return nil, nil
	}
	token, err := clientprofile.EnsureToken(cfg.DataDirectory)
	if err != nil {
		return nil, err
	}
	// Before the first Apply: without geo databases `mihomo -t` downloads
	// them through a proxy that is not up yet (#51 R6).
	if executable, err := os.Executable(); err == nil {
		if seeded, err := clientprofile.SeedBundledGeoData(executable, filepath.Dir(cfg.RuntimeConfigPath)); err != nil {
			logger.Warn("seed bundled geo data failed", "component", "clientprofile", "error", err)
		} else if len(seeded) > 0 {
			logger.Info("seeded bundled geo data", "component", "clientprofile", "files", seeded)
		}
	}
	verge := clientprofile.NewVergeDetector()
	options := []clientprofile.Option{
		clientprofile.WithFetcher(clientprofile.SubscriptionFetcher{Loader: subscription.NewDefaultSourceLoader()}),
		clientprofile.WithLogger(logger),
		clientprofile.WithStaticPorts(staticPorts(cfg, database)),
		clientprofile.WithGeoDataDirectory(filepath.Dir(cfg.RuntimeConfigPath)),
		clientprofile.WithVergeDetector(verge),
		clientprofile.WithNodeConverter(mihomo.ClientNodeConverter{}),
		clientprofile.WithIPAuditStore(database),
		clientprofile.WithSpeedStore(database),
		// A restart leaves the desktop proxy on: Mihomo outlives this process
		// unless the same marker stops it too.
		clientprofile.WithStopOnExitMarker(filepath.Join(cfg.DataDirectory, mihomo.StopOnExitMarkerName)),
	}
	var systemProxy *sysproxy.Service
	if proxyConfig, err := sysproxy.DefaultConfig(); err != nil {
		logger.Warn("system proxy unavailable", "component", "sysproxy", "error", err)
	} else if proxy, err := sysproxy.New(proxyConfig.WithLogger(logger)); err != nil {
		logger.Warn("system proxy unavailable", "component", "sysproxy", "error", err)
	} else {
		options = append(options, clientprofile.WithSystemProxy(proxy))
		systemProxy = proxy
	}
	service, err := clientprofile.NewService(database, secretBox, options...)
	if err != nil {
		return nil, err
	}
	tokenFile, err := filepath.Abs(filepath.Join(cfg.DataDirectory, clientprofile.TokenFileName))
	if err != nil {
		return nil, err
	}
	// ssh outlives an hx-pxyd restart or update (#100, as #61 for Mihomo);
	// the tray's quit marker stops it with the daemon.
	forwardOptions := []portforward.Option{
		portforward.WithLogger(logger),
		portforward.WithStateDirectory(filepath.Join(cfg.DataDirectory, "forwards")),
		portforward.WithStopOnExitMarker(filepath.Join(cfg.DataDirectory, mihomo.StopOnExitMarkerName)),
	}
	if units, err := portforward.DefaultUnits(); err != nil {
		logger.Warn("systemd port forward import unavailable", "component", "portforward", "error", err)
	} else {
		forwardOptions = append(forwardOptions, portforward.WithUnits(units))
	}
	forwards, err := portforward.NewService(database, forwardOptions...)
	if err != nil {
		return nil, err
	}
	logger.Info("client layer enabled", "component", "clientprofile", "profile", cfg.ProfileName())
	return &clientProfile{
		service: service, token: token, tokenFile: tokenFile, optional: !cfg.IsClient(),
		follower: newServingFollower(service, logger), forwards: forwards,
		envRepair: newEnvRepairWiring(cfg, systemProxy, verge),
	}, nil
}

// managerOption merges the client document into every compile.
func (c *clientProfile) managerOption() mihomo.ManagerOption {
	if c == nil {
		return nil
	}
	options := []mihomo.ManagerOption{
		mihomo.WithClientSource(c.service),
		mihomo.WithServingHook(c.follower.observe),
	}
	if c.optional {
		options = append(options, mihomo.WithClientLayerOptional())
	}
	if helper := tunDNSHelper(); helper != nil {
		options = append(options, mihomo.WithTUNLinkDNS(helper...))
	}
	return func(manager *mihomo.Manager) error {
		for _, option := range options {
			if err := option(manager); err != nil {
				return err
			}
		}
		return nil
	}
}

// entryEgressPinned is whether a unified entry dial leaving the host binds
// the egress interface: not while another TUN owns the default route, and
// never in the client's service role (clientprofile/role.go).
func (c *clientProfile) entryEgressPinned() func() bool {
	return func() bool {
		if c != nil && c.service.ServiceRole() {
			return false
		}
		return len(mihomo.ForeignTUNs()) == 0
	}
}

// advertisedTokenFile is the token path /api/v1/system/info tells local
// callers about; empty without the client layer.
func (c *clientProfile) advertisedTokenFile() string {
	if c == nil {
		return ""
	}
	return c.tokenFile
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
	c.follower.start()
}

// stop restores the desktop proxy on a graceful exit that stops the data
// plane too (the stop-on-exit marker exists); a restart leaves it alone. It
// runs before mihomoManager.Close, which removes the marker.
func (c *clientProfile) stop(logger *slog.Logger) {
	if c == nil {
		return
	}
	// The follower stops first, so nothing writes the desktop proxy again
	// after Shutdown restores it.
	c.follower.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := c.service.Shutdown(ctx); err != nil {
		logger.Error("restore system proxy at shutdown failed", "component", "sysproxy", "error", err)
	}
}

func (c *clientProfile) apiOptions(logs *proxylog.Service, manager *mihomo.Manager, logger *slog.Logger) []api.Option {
	if c == nil {
		return nil
	}
	options := []api.Option{api.WithClient(c.service, c.token), api.WithClientLogs(logs), api.WithForwards(c.forwards, c.service)}
	if repair := c.envRepairOption(manager, logger); repair != nil {
		options = append(options, repair)
		c.envRepairServed = true
	}
	return options
}

// backgroundTask is the remote profile auto update; nil in the server profile.
func (c *clientProfile) backgroundTask() func(context.Context) error {
	if c == nil {
		return nil
	}
	return c.service.RunAutoUpdate
}

// forwardsTask supervises the SSH port forwards; nil without the client layer.
func (c *clientProfile) forwardsTask() func(context.Context) error {
	if c == nil {
		return nil
	}
	return c.forwards.Run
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
