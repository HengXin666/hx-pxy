package clientprofile

import (
	"context"
	"errors"
	"fmt"
)

// Role is what the desktop daemon is to this machine (docs/CLIENT.md §角色).
type Role string

const (
	// RoleService runs hx-pxy's own listeners, proxy services, Agent/MCP,
	// client API, subscriptions and node tests, and nothing else: no TUN, no
	// desktop system proxy, no DNS takeover, no pinned outbound, and Clash
	// Verge is never touched. Another proxy (Clash Verge) stays the desktop's.
	RoleService Role = "service"
	// RoleDesktop is the full desktop proxy: TUN and the system proxy follow
	// their switches, and Clash Verge is taken over when switched here.
	RoleDesktop Role = "desktop"
)

// Why the role is what it is (Status.Role.Reason).
const (
	RoleReasonUser       = "user"
	RoleReasonVerge      = "verge_detected"
	RoleReasonForeignTUN = "foreign_tun"
	RoleReasonAlone      = "no_other_proxy"
)

// What switching to the desktop proxy takes over (RoleStatus.Takeover).
const (
	TakeoverVergeGUI       = "verge_gui"
	TakeoverVergeCore      = "verge_core"
	TakeoverVergeAutostart = "verge_autostart"
	TakeoverForeignTUN     = "foreign_tun"
	TakeoverTUN            = "tun"
	TakeoverSystemProxy    = "system_proxy"
)

// ErrConfirmRequired answers a switch to the desktop proxy that was not
// confirmed; RoleStatus.Takeover lists what it would take over.
var ErrConfirmRequired = errors.New("confirmation_required")

// ErrServiceRole answers a TUN or system proxy switch while the daemon is a
// service: those belong to the desktop proxy role.
var ErrServiceRole = errors.New("service_role")

// RoleStatus is Status.Role.
type RoleStatus struct {
	Current Role   `json:"current"`
	Reason  string `json:"reason"`
	// Summary says the role in plain words, for the overview and diagnosis.
	Summary string `json:"summary"`
	// Takeover lists what a switch to the desktop proxy would take over
	// now (Takeover* codes); empty in the desktop role.
	Takeover []string `json:"takeover"`
}

func ValidRole(role Role) bool { return role == RoleService || role == RoleDesktop }

// desktop reports whether the TUN, the system proxy and the Verge takeover
// may act. A settings document from before roles has no role until Startup
// resolves it, and reads as the desktop proxy it always was.
func (s Settings) desktop() bool { return s.Role != RoleService }

// defaultRole is the role an install without one gets: the service when
// another proxy is on this machine, else the desktop proxy.
func defaultRole(found ForeignProxy, foreignTUN []string) (Role, string) {
	switch {
	case found.verge():
		return RoleService, RoleReasonVerge
	case len(foreignTUN) > 0:
		return RoleService, RoleReasonForeignTUN
	}
	return RoleDesktop, RoleReasonAlone
}

func roleSummary(role Role) string {
	if role == RoleService {
		return "服务: 只跑 hx-pxy 自己的监听器, 代理服务和 Agent 接口; 不开 TUN, 不改系统代理和 DNS, 不碰 Clash Verge"
	}
	return "桌面代理: hx-pxy 接管本机上网 (TUN / 系统代理按开关)"
}

// roleStatus is Status.Role.
func roleStatus(settings Settings, found ForeignProxy) RoleStatus {
	role := settings.Role
	if role == "" {
		role = RoleDesktop
	}
	status := RoleStatus{Current: role, Reason: settings.RoleReason, Summary: roleSummary(role), Takeover: []string{}}
	if role == RoleDesktop {
		return status
	}
	status.Takeover = takeoverPlan(settings, found)
	return status
}

// takeoverPlan lists what a switch to the desktop proxy would take over.
func takeoverPlan(settings Settings, found ForeignProxy) []string {
	plan := make([]string, 0, 6)
	for _, process := range found.Processes {
		if matchesComm(process.Comm, vergeGUINames) {
			plan = append(plan, TakeoverVergeGUI)
			break
		}
	}
	if found.Service != nil {
		plan = append(plan, TakeoverVergeCore, TakeoverVergeAutostart)
	} else if len(found.Processes) > 0 {
		plan = append(plan, TakeoverVergeAutostart)
	}
	if len(found.TUN) > 0 {
		plan = append(plan, TakeoverForeignTUN)
	}
	if settings.TUN {
		plan = append(plan, TakeoverTUN)
	}
	if settings.SystemProxy {
		plan = append(plan, TakeoverSystemProxy)
	}
	return plan
}

// resolveRole gives an install without a role its default and persists it,
// before the first Apply (Startup). An existing role, the user's own or an
// earlier default, is kept.
func (s *Service) resolveRole(ctx context.Context, found ForeignProxy, foreignTUN []string) (Settings, error) {
	settings, err := s.Settings(ctx)
	if err != nil || settings.Role != "" {
		s.serviceRole.Store(err == nil && settings.Role == RoleService)
		return settings, err
	}
	settings.Role, settings.RoleReason = defaultRole(found, foreignTUN)
	if settings.Role == RoleService {
		settings.Ports = s.servicePorts(settings.Ports)
	}
	if err := s.saveSettings(ctx, settings); err != nil {
		return settings, err
	}
	s.serviceRole.Store(settings.Role == RoleService)
	s.logger.Info("client role chosen", "component", "clientprofile", "role", settings.Role, "reason", settings.RoleReason)
	return settings, nil
}

/*
SetRole switches the role. A switch to the desktop proxy while it would take
something over needs confirm; without it the answer is ErrConfirmRequired
and Status.Role.Takeover says what. The switch persists, applies, and then
(desktop) takes over from Clash Verge or (service) hands the system proxy
back.
服务 / 桌面代理两种角色: 服务角色不碰 TUN, 系统代理, DNS 和 Clash Verge
.agents/notes/implemented/feature/2026-12-29-service-role.md
*/
func (s *Service) SetRole(ctx context.Context, role Role, confirm bool, expected *uint64) error {
	if !ValidRole(role) {
		return fmt.Errorf("%w: role must be service or desktop", ErrInvalid)
	}
	found := s.currentForeignProxy(ctx)
	settings, err := s.switchRole(ctx, role, confirm, expected, found)
	if err != nil {
		return err
	}
	s.logger.Info("client role switched", "component", "clientprofile", "role", role)
	// After mu is released: stopping the Verge GUI waits for it to exit.
	if role == RoleDesktop {
		s.takeOverVerge(ctx, found, settings)
		return s.reconcileSystemProxy(ctx)
	}
	if s.systemProxy != nil && s.systemProxy.Pending() {
		return s.systemProxy.Disable(ctx)
	}
	return nil
}

func (s *Service) switchRole(ctx context.Context, role Role, confirm bool, expected *uint64, found ForeignProxy) (Settings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return Settings{}, err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return Settings{}, err
	}
	if role == RoleDesktop && current.settings.Role != RoleDesktop && !confirm &&
		len(takeoverPlan(current.settings, found)) > 0 {
		return Settings{}, ErrConfirmRequired
	}
	next := current
	next.settings.Role, next.settings.RoleReason = role, RoleReasonUser
	if role == RoleService {
		next.settings.Ports = s.servicePorts(next.settings.Ports)
	}
	err = s.commit(ctx, next, true,
		func(ctx context.Context) error { return s.saveSettings(ctx, next.settings) },
		func(ctx context.Context) error { return s.saveSettings(ctx, current.settings) })
	if err == nil {
		s.serviceRole.Store(role == RoleService)
	}
	return next.settings, err
}

// ServiceRole reports the service role as last resolved or switched; false
// before Startup resolves it. Cheap: read on every unified entry dial.
func (s *Service) ServiceRole() bool { return s.serviceRole.Load() }

// currentForeignProxy is detectForeignProxy with the data plane's foreign TUNs.
func (s *Service) currentForeignProxy(ctx context.Context) ForeignProxy {
	var foreignTUN []string
	if s.dataplane != nil {
		foreignTUN = s.dataplane.TUNAvailability(ctx).Foreign
	}
	return s.detectForeignProxy(ctx, foreignTUN)
}
