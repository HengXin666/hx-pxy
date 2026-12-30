package clientprofile

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// SetMode switches rule / global / direct.
func (s *Service) SetMode(ctx context.Context, mode Mode, expected *uint64) error {
	if !ValidMode(mode) {
		return fmt.Errorf("%w: mode must be rule, global or direct", ErrInvalid)
	}
	return s.updateSettings(ctx, expected, func(settings *Settings) error {
		settings.Mode, settings.ModeChosen, settings.ModeNotice = mode, true, ""
		return nil
	})
}

// SetTUN turns the client TUN on or off; turning it on while it is
// unavailable is ErrTUNUnavailable, and in the service role ErrServiceRole.
func (s *Service) SetTUN(ctx context.Context, enabled bool, expected *uint64) error {
	if enabled {
		if err := s.requireDesktop(ctx); err != nil {
			return err
		}
	}
	if enabled && s.dataplane != nil {
		if availability := s.dataplane.TUNAvailability(ctx); !availability.Available {
			return fmt.Errorf("%w: %s", ErrTUNUnavailable, availability.Reason)
		}
	}
	return s.updateSettings(ctx, expected, func(settings *Settings) error {
		settings.TUN = enabled
		return nil
	})
}

// requireDesktop refuses a desktop switch (TUN, system proxy) in the service role.
func (s *Service) requireDesktop(ctx context.Context) error {
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if !settings.desktop() {
		return fmt.Errorf("%w: switch to the desktop proxy role first", ErrServiceRole)
	}
	return nil
}

func (s *Service) updateSettings(ctx context.Context, expected *uint64, change func(*Settings) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return err
	}
	next := current
	if err := change(&next.settings); err != nil {
		return err
	}
	return s.commit(ctx, next, true,
		func(ctx context.Context) error { return s.saveSettings(ctx, next.settings) },
		func(ctx context.Context) error { return s.saveSettings(ctx, current.settings) })
}

// SetSystemProxy points the desktop at the client mixed port, or restores
// what the desktop had before.
func (s *Service) SetSystemProxy(ctx context.Context, enabled bool, expected *uint64) error {
	if s.systemProxy == nil {
		return fmt.Errorf("%w: system proxy is not available", ErrInvalid)
	}
	if enabled {
		if err := s.requireDesktop(ctx); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return err
	}
	return s.setSystemProxyLocked(ctx, enabled)
}

// Startup runs once before the first Apply: it gives an install without a
// role its default, warns once when Clash Verge is there and, in the
// desktop proxy role only, takes over from it; then it reconciles the
// system proxy with the stored switch.
func (s *Service) Startup(ctx context.Context) error {
	var foreignTUN []string
	if s.dataplane != nil {
		foreignTUN = s.dataplane.TUNAvailability(ctx).Foreign
	}
	found := s.detectForeignProxy(ctx, foreignTUN)
	settings, err := s.resolveRole(ctx, found, foreignTUN)
	if err != nil {
		// Unknown role: act as the service, which touches nothing.
		s.logger.Warn("resolve client role failed", "component", "clientprofile", "error", err)
		settings.Role = RoleService
	}
	s.leaveUnchosenGlobal(ctx)
	s.warnForeignProxy(found, settings)
	s.takeOverVerge(ctx, found, settings)
	s.startAutoAudit()
	return s.reconcileSystemProxy(ctx)
}

// reconcileSystemProxy restores a restore record left behind while the
// switch is off or the role is the service (the trace of a crash, or of the
// desktop role before); a switch that is on in the desktop role is written
// again.
func (s *Service) reconcileSystemProxy(ctx context.Context) error {
	if s.systemProxy == nil {
		return nil
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if !settings.SystemProxy || !settings.desktop() {
		if s.systemProxy.Pending() {
			return s.systemProxy.Disable(ctx)
		}
		return nil
	}
	port := s.servedMixedPort(settings)
	if port == 0 {
		return nil
	}
	return s.systemProxy.Enable(ctx, "127.0.0.1", port)
}

// FollowDataPlane keeps the desktop proxy off a dead port (issue #51 R7):
// once Mihomo serves (again) it also restores the selections (autopick.go);
// with no data plane serving it restores what the desktop had, and once one
// serves again it reconciles with the stored switch. The stored switch
// itself never changes, and nothing here touches Clash Verge.
func (s *Service) FollowDataPlane(ctx context.Context, serving bool) error {
	if serving && s.dataplane != nil {
		// a (re)started Mihomo starts select groups on their first member
		defer s.restoreSelections(ctx, "")
	}
	if s.systemProxy == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if serving {
		return s.reconcileSystemProxy(ctx)
	}
	if !s.systemProxy.Pending() {
		return nil
	}
	return s.systemProxy.Disable(ctx)
}

// WithStopOnExitMarker names the stop-on-exit marker (the data plane's
// `dataplane.stop-on-exit`). With it, Shutdown restores the desktop proxy
// only when the marker exists, i.e. when Mihomo stops with this daemon.
func WithStopOnExitMarker(path string) Option {
	return func(s *Service) { s.stopOnExitMarker = path }
}

/*
Shutdown restores the desktop proxy on a graceful exit that also stops the data
plane; the stored switch stays on, so the next start writes it again. A plain
restart leaves the desktop proxy alone: Mihomo keeps serving the mixed port, and
toggling the proxy off and on would show the user a blip for nothing. A crash
or kill never gets here; Startup and FollowDataPlane still repair those.
.agents/notes/implemented/feature/2026-12-23-invisible-daemon-restart.md
*/
func (s *Service) Shutdown(ctx context.Context) error {
	s.stopIPAudit()
	if s.systemProxy == nil || !s.systemProxy.Pending() {
		return nil
	}
	if s.stopOnExitMarker != "" {
		if _, err := os.Stat(s.stopOnExitMarker); errors.Is(err, os.ErrNotExist) {
			s.logger.Info("system proxy left on for the next daemon: the data plane keeps serving",
				"component", "sysproxy")
			return nil
		}
	}
	return s.systemProxy.Disable(ctx)
}

func (s *Service) requireDataplane() error {
	if s.dataplane == nil {
		return ErrDataplaneNotReady
	}
	return nil
}

// Groups lists the profile's groups and GLOBAL from the running data plane.
func (s *Service) Groups(ctx context.Context) ([]Group, error) {
	if err := s.requireDataplane(); err != nil {
		return nil, err
	}
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return nil, err
	}
	return s.markHidden(ctx, groups), nil
}

// SelectGroup selects a member and remembers it for the active profile.
func (s *Service) SelectGroup(ctx context.Context, group, member string, expected *uint64) (Group, error) {
	if err := s.requireDataplane(); err != nil {
		return Group{}, err
	}
	if strings.TrimSpace(group) == "" || strings.TrimSpace(member) == "" {
		return Group{}, fmt.Errorf("%w: group and now are required", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return Group{}, err
	}
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return Group{}, err
	}
	found, previous := false, ""
	for _, candidate := range groups {
		if candidate.Name == group {
			found, previous = true, candidate.Now
		}
	}
	if !found {
		return Group{}, ErrNotFound
	}
	if err := s.dataplane.SelectProxy(ctx, group, member); err != nil {
		return Group{}, fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return Group{}, err
	}
	if settings.CloseOnSwitch && previous != member {
		s.closeAfterSwitch(ctx, group)
	}
	if settings.ActiveProfile != "" {
		if err := s.repository.PutClientSelection(ctx, store.ClientSelectionRecord{
			ProfileID: settings.ActiveProfile, GroupName: group, Now: member,
		}); err != nil {
			return Group{}, err
		}
	}
	s.bump()
	s.events.notifyGroups()
	groups, err = s.dataplane.ClientGroups(ctx)
	if err != nil {
		return Group{}, err
	}
	for _, candidate := range groups {
		if candidate.Name == group {
			return candidate, nil
		}
	}
	return Group{}, ErrNotFound
}

// closeSwitchTimeout bounds closing the old connections after a switch; the
// selection itself already succeeded, so a slow close never fails it.
const closeSwitchTimeout = 5 * time.Second

// closeAfterSwitch closes the connections still pinned to the member the
// user just left, so programs reconnect through the new one instead of
// hanging on a tunnel to the old node (issue #53). Only the user's own
// selection does this: the probe group (probe.go) and the selections
// restored after an apply (service.go apply) call SelectProxy directly.
func (s *Service) closeAfterSwitch(ctx context.Context, group string) {
	closeContext, cancel := context.WithTimeout(context.WithoutCancel(ctx), closeSwitchTimeout)
	defer cancel()
	closed, err := s.dataplane.CloseConnectionsVia(closeContext, group)
	if err != nil {
		s.logger.Warn("close connections after switch failed", "component", "clientprofile", "group", group, "closed", closed, "error", err)
		return
	}
	if closed > 0 {
		s.logger.Info("closed connections after switch", "component", "clientprofile", "group", group, "closed", closed)
	}
}

// SetCloseOnSwitch turns closing the old connections on a switch on or off.
// It changes no data plane document, so nothing is applied.
func (s *Service) SetCloseOnSwitch(ctx context.Context, enabled bool, expected *uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return err
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if settings.CloseOnSwitch == enabled {
		return nil
	}
	settings.CloseOnSwitch = enabled
	if err := s.saveSettings(ctx, settings); err != nil {
		return err
	}
	s.bump()
	return nil
}

// DelayRequest is the body of the delay endpoints.
type DelayRequest struct {
	URL       string `json:"url"`
	TimeoutMs int    `json:"timeoutMs"`
}

const defaultDelayURL = "https://www.gstatic.com/generate_204"

func (r DelayRequest) normalize() (string, time.Duration, error) {
	target := strings.TrimSpace(r.URL)
	if target == "" {
		target = defaultDelayURL
	}
	parsed, err := url.Parse(target)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", 0, fmt.Errorf("%w: url must be http or https", ErrInvalid)
	}
	timeout := time.Duration(r.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	if timeout > 30*time.Second {
		timeout = 30 * time.Second
	}
	return target, timeout, nil
}

// GroupDelay tests every member; 0 is a timeout.
func (s *Service) GroupDelay(ctx context.Context, group string, request DelayRequest) (map[string]int, error) {
	if err := s.requireDataplane(); err != nil {
		return nil, err
	}
	defer s.userTest()()
	target, timeout, err := request.normalize()
	if err != nil {
		return nil, err
	}
	result, err := s.dataplane.GroupDelay(ctx, group, target, timeout)
	if err != nil {
		return nil, err
	}
	s.events.notifyGroups()
	return result, nil
}

// ProxyDelay tests one proxy; 0 is a timeout.
func (s *Service) ProxyDelay(ctx context.Context, proxy string, request DelayRequest) (int, error) {
	if err := s.requireDataplane(); err != nil {
		return 0, err
	}
	defer s.userTest()()
	target, timeout, err := request.normalize()
	if err != nil {
		return 0, err
	}
	delay, err := s.dataplane.ProxyDelay(ctx, proxy, target, timeout)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return 0, err
		}
		delay = 0
	}
	s.events.notifyGroups()
	return delay, nil
}

func (s *Service) CloseConnection(ctx context.Context, id string) error {
	if err := s.requireDataplane(); err != nil {
		return err
	}
	return s.dataplane.CloseConnection(ctx, id)
}

func (s *Service) CloseConnections(ctx context.Context) error {
	if err := s.requireDataplane(); err != nil {
		return err
	}
	return s.dataplane.CloseConnections(ctx)
}

// Rules lists the rules the running data plane holds with their sources.
func (s *Service) Rules(ctx context.Context) ([]Rule, error) {
	if err := s.requireDataplane(); err != nil {
		return nil, err
	}
	return s.dataplane.ClientRules(ctx)
}
