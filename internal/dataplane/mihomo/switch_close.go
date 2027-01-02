package mihomo

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// The data plane side of the switch close path (internal/switchclose): the
// connection table, a member health check, the automatic groups' members and
// the running proxy names, all over the control socket.

const (
	// memberAliveTimeout bounds the health check smart mode runs on the
	// member a group left; it sits inside the close's five seconds.
	memberAliveTimeout = 1500 * time.Millisecond
	// autoGroupsRelist is how long the list of url-test / fallback groups
	// is trusted between applies before /proxies is read whole again.
	autoGroupsRelist = 10 * time.Minute
	// maxWatchedAutoGroups bounds the per-group reads of one poll.
	maxWatchedAutoGroups = 32
)

// switchCloseState is the Manager's part of the switch close watcher.
type switchCloseState struct {
	applied atomic.Pointer[func()]

	mu        sync.Mutex
	autoNames []string // url-test / fallback groups, sorted
	listedAt  time.Time
	stale     bool // an apply happened since listedAt
}

// SetAppliedHook calls hook (without m.mu, and it must not block) after every
// Apply that succeeded; the switch close watcher sweeps removed nodes on it.
func (m *Manager) SetAppliedHook(hook func()) {
	m.switching.applied.Store(&hook)
}

func (m *Manager) notifyApplied() {
	m.switching.mu.Lock()
	m.switching.stale = true
	m.switching.mu.Unlock()
	if hook := m.switching.applied.Load(); hook != nil && *hook != nil {
		(*hook)()
	}
}

// SwitchController is the connection table and health check the switch close
// path runs on.
/*
所有换出口的路径走同一条关闭路径; smart 模式旧成员还通时保留长连接
.agents/notes/implemented/feature/2027-01-02-switch-close-paths.md
*/
func (m *Manager) SwitchController() switchclose.Controller { return switchController{manager: m} }

type switchController struct{ manager *Manager }

func (c switchController) Connections(ctx context.Context) ([]switchclose.Conn, error) {
	snapshot, err := c.manager.Connections(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]switchclose.Conn, 0, len(snapshot.Items))
	for _, item := range snapshot.Items {
		out = append(out, switchclose.Conn{
			ID: item.ID, Chains: item.Chains, Network: item.Network, DestinationPort: destinationPort(item.Destination),
			Upload: item.Upload, Download: item.Download, Start: item.Start,
		})
	}
	return out, nil
}

// destinationPort reads the port off host:port or [v6]:port; 0 when none.
func destinationPort(destination string) int {
	index := strings.LastIndexByte(destination, ':')
	if index < 0 || (strings.Count(destination, ":") > 1 && !strings.HasPrefix(destination, "[")) {
		return 0 // no port, or a bare IPv6 address without one
	}
	port, _ := strconv.Atoi(destination[index+1:])
	return port
}

func (c switchController) CloseConnection(ctx context.Context, id string) error {
	if err := c.manager.CloseConnection(ctx, id); err != nil && !errors.Is(err, clientprofile.ErrNotFound) {
		return err
	}
	return nil
}

// MemberAlive: a member Mihomo already marks dead, or that no longer exists,
// is dead; otherwise one short delay test decides.
func (c switchController) MemberAlive(ctx context.Context, name string) (bool, error) {
	var detail controllerProxy
	status, err := c.manager.controllerCall(ctx, http.MethodGet, "/proxies/"+url.PathEscape(name), nil, 2*time.Second, &detail)
	if status == http.StatusNotFound {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if detail.Alive != nil && !*detail.Alive {
		return false, nil
	}
	delay, err := c.manager.ProxyDelay(ctx, name, exitIPProbeURL, memberAliveTimeout)
	if err != nil {
		return false, err
	}
	return delay > 0, nil
}

type proxyBrief struct {
	Type string `json:"type"`
	Now  string `json:"now"`
}

func autoGroupType(runtime string) bool {
	switch strings.ToLower(runtime) {
	case "urltest", "fallback":
		return true
	}
	return false
}

// AutoGroupNows answers the member each url-test / fallback group is on. It
// reads /proxies whole only after an apply or every autoGroupsRelist (a
// profile can hold thousands of nodes, #193); otherwise one small read per
// group, at most maxWatchedAutoGroups.
func (m *Manager) AutoGroupNows(ctx context.Context) (map[string]string, error) {
	m.switching.mu.Lock()
	names := m.switching.autoNames
	relist := m.switching.stale || m.switching.listedAt.IsZero() || time.Since(m.switching.listedAt) >= autoGroupsRelist
	m.switching.mu.Unlock()
	if relist {
		return m.listAutoGroups(ctx)
	}
	nows := make(map[string]string, len(names))
	for _, name := range names {
		var detail proxyBrief
		status, err := m.controllerCall(ctx, http.MethodGet, "/proxies/"+url.PathEscape(name), nil, 5*time.Second, &detail)
		if status == http.StatusNotFound {
			m.switching.mu.Lock()
			m.switching.stale = true
			m.switching.mu.Unlock()
			continue
		}
		if err != nil {
			return nil, err
		}
		nows[name] = detail.Now
	}
	return nows, nil
}

func (m *Manager) listAutoGroups(ctx context.Context) (map[string]string, error) {
	var payload struct {
		Proxies map[string]proxyBrief `json:"proxies"`
	}
	if _, err := m.controllerCall(ctx, http.MethodGet, "/proxies", nil, 5*time.Second, &payload); err != nil {
		return nil, err
	}
	names := make([]string, 0)
	for name, proxy := range payload.Proxies {
		if autoGroupType(proxy.Type) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	if len(names) > maxWatchedAutoGroups {
		names = names[:maxWatchedAutoGroups]
	}
	nows := make(map[string]string, len(names))
	for _, name := range names {
		nows[name] = payload.Proxies[name].Now
	}
	m.switching.mu.Lock()
	m.switching.autoNames, m.switching.listedAt, m.switching.stale = names, time.Now(), false
	m.switching.mu.Unlock()
	return nows, nil
}

// ProxyNames answers every proxy and group the running configuration has.
func (m *Manager) ProxyNames(ctx context.Context) (map[string]bool, error) {
	var payload struct {
		Proxies map[string]struct{} `json:"proxies"`
	}
	if _, err := m.controllerCall(ctx, http.MethodGet, "/proxies", nil, 5*time.Second, &payload); err != nil {
		return nil, err
	}
	names := make(map[string]bool, len(payload.Proxies))
	for name := range payload.Proxies {
		names[name] = true
	}
	return names, nil
}

// GroupNow answers the member any group is on (the server profile's groups
// included); Selecting reads it before a selection.
func (m *Manager) GroupNow(ctx context.Context, group string) (string, error) {
	var detail proxyBrief
	if _, err := m.controllerCall(ctx, http.MethodGet, "/proxies/"+url.PathEscape(group), nil, 5*time.Second, &detail); err != nil {
		return "", err
	}
	return detail.Now, nil
}
