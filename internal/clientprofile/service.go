package clientprofile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
	"github.com/HengXin666/hx-pxy/internal/sysproxy"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
)

// SettingsMetadataKey holds the client Settings document.
const SettingsMetadataKey = "client_settings"

// Repository is the store surface the client service uses.
type Repository interface {
	ListClientProfiles(context.Context) ([]store.ClientProfileRecord, error)
	GetClientProfile(context.Context, string) (store.ClientProfileRecord, error)
	GetClientProfileByVergeUID(context.Context, string) (store.ClientProfileRecord, error)
	PutClientProfile(context.Context, store.ClientProfileRecord) error
	DeleteClientProfile(context.Context, string) error
	ListClientEnhancements(context.Context, string) ([]store.ClientEnhancementRecord, error)
	PutClientEnhancement(context.Context, store.ClientEnhancementRecord) error
	ListClientSelections(context.Context, string) ([]store.ClientSelectionRecord, error)
	PutClientSelection(context.Context, store.ClientSelectionRecord) error
	GetMetadata(context.Context, string) (string, error)
	SetMetadata(context.Context, string, string) error
}

// Cipher seals subscription URLs at rest.
type Cipher interface {
	Seal([]byte, []byte) ([]byte, error)
	Open([]byte, []byte) ([]byte, error)
}

// SystemProxy is the desktop system proxy switch (internal/sysproxy).
type SystemProxy interface {
	Enable(ctx context.Context, host string, port int) error
	Disable(ctx context.Context) error
	// Applied reads back whether the desktop's current proxy points at
	// host:port (systemProxy.applied, R13).
	Applied(ctx context.Context, host string, port int) (bool, error)
	Pending() bool
	Desktop() string
	Bypass() []string
	ReadAll(ctx context.Context) []sysproxy.BackendValue
}

// StaticPorts reports the control plane's own entry points for /status.
type StaticPorts func(context.Context) (sharedInbound, entry int)

// Service is the client profile application service. Writes are serialized
// by mu; revision is the in-memory state version of CLIENT_API §2.
type Service struct {
	geoDataDirectory string
	repository       Repository
	cipher           Cipher
	fetcher          Fetcher
	dataplane        Dataplane
	systemProxy      SystemProxy
	staticPorts      StaticPorts
	vergeDetector    *VergeDetector
	nodeConverter    NodeConverter
	logger           *slog.Logger
	now              func() time.Time
	// stopOnExitMarker: Shutdown restores the desktop proxy only when this
	// file exists (service_runtime.go); empty restores on every exit.
	stopOnExitMarker string
	// portFree reports whether a loopback port is free (role_ports.go);
	// nil tries to listen on it.
	portFree func(int) bool

	mu       sync.Mutex
	probeMu  sync.Mutex // one latency or speed test through the probe at a time (probe.go)
	diagMu   sync.Mutex // one diagnosis at a time (diagnose.go)
	leakMu   sync.Mutex // one leak check at a time (leak_check.go)
	revision atomic.Uint64
	// serviceRole mirrors Settings.Role == RoleService (role.go).
	serviceRole atomic.Bool
	events      *broadcaster
	traffic     trafficCache
	usage       *usage.Ledger
	apps        usage.Apps
	// delaySlots is shared by every ProxyDelays batch (delay_batch.go)
	delaySlots chan struct{}
	// ipAudit is nil without WithIPAuditStore (ip_audit.go)
	ipAudit *ipAuditRunner
}

type Option func(*Service)

func WithFetcher(fetcher Fetcher) Option       { return func(s *Service) { s.fetcher = fetcher } }
func WithSystemProxy(proxy SystemProxy) Option { return func(s *Service) { s.systemProxy = proxy } }
func WithStaticPorts(ports StaticPorts) Option { return func(s *Service) { s.staticPorts = ports } }
func WithLogger(logger *slog.Logger) Option    { return func(s *Service) { s.logger = logger } }
func WithClock(now func() time.Time) Option    { return func(s *Service) { s.now = now } }
func WithDataplane(dataplane Dataplane) Option { return func(s *Service) { s.dataplane = dataplane } }
func WithApps(apps usage.Apps) Option          { return func(s *Service) { s.apps = apps } }

// WithVergeDetector turns on the Clash Verge leftover detection behind
// Status.ForeignProxy and the startup warning; without it both find nothing.
func WithVergeDetector(detector *VergeDetector) Option {
	return func(s *Service) { s.vergeDetector = detector }
}

func NewService(repository Repository, cipher Cipher, options ...Option) (*Service, error) {
	if repository == nil || cipher == nil {
		return nil, errors.New("client profile repository and cipher are required")
	}
	service := &Service{
		repository: repository,
		cipher:     cipher,
		logger:     slog.Default(),
		now:        time.Now,
		events:     newBroadcaster(),
		delaySlots: make(chan struct{}, DelayBatchConcurrency),
		usage:      usage.NewLedger(),
		apps:       usage.NewDesktopApps(),
	}
	for _, option := range options {
		option(service)
	}
	return service, nil
}

// AttachDataplane closes the construction cycle: the data plane compiler
// reads this service's document, and this service applies through it.
func (s *Service) AttachDataplane(dataplane Dataplane) { s.dataplane = dataplane }

// Revision is the current state version.
func (s *Service) Revision() uint64 { return s.revision.Load() }

// Subscribe opens change signals for one event stream.
func (s *Service) Subscribe() (*Subscription, error) { return s.events.subscribe() }

// GroupsGeneration counts the groups change signals sent so far.
func (s *Service) GroupsGeneration() uint64 { return s.events.groupsGeneration.Load() }

func (s *Service) bump() {
	s.revision.Add(1)
	s.events.notifyState()
}

// Revise runs a change to a resource another service owns (port forwards,
// CLIENT_API §3.8) under the client revision: it checks If-Match, runs
// change, and bumps the revision when change succeeds, all under mu.
func (s *Service) Revise(expected *uint64, change func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	s.bump()
	return nil
}

// checkRevision compares an If-Match value; nil means the caller sent none.
func (s *Service) checkRevision(expected *uint64) error {
	if expected != nil && *expected != s.revision.Load() {
		return ErrRevisionConflict
	}
	return nil
}

// Settings returns the persisted client switches.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	raw, err := s.repository.GetMetadata(ctx, SettingsMetadataKey)
	if errors.Is(err, store.ErrNotFound) || err == nil && strings.TrimSpace(raw) == "" {
		return DefaultSettings(), nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("load client settings: %w", err)
	}
	settings := DefaultSettings()
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return Settings{}, fmt.Errorf("decode client settings: %w", err)
	}
	if !ValidMode(settings.Mode) {
		settings.Mode = ModeRule
	}
	return settings, nil
}

func (s *Service) saveSettings(ctx context.Context, settings Settings) error {
	encoded, err := json.Marshal(settings)
	if err != nil {
		return fmt.Errorf("encode client settings: %w", err)
	}
	return s.repository.SetMetadata(ctx, SettingsMetadataKey, string(encoded))
}

// Status is GET /status (CLIENT_API §3.1).
type Status struct {
	Revision      uint64            `json:"revision"`
	Mode          Mode              `json:"mode"`
	TUN           TUNStatus         `json:"tun"`
	TUNBypass     TUNBypass         `json:"tunBypass"`
	SystemProxy   SystemProxyStatus `json:"systemProxy"`
	Ports         StatusPorts       `json:"ports"`
	ActiveProfile string            `json:"activeProfile"`
	Dataplane     DataplaneStatus   `json:"dataplane"`
	ForeignTUN    []string          `json:"foreignTun"`
	// ForeignProxy is what is left of Clash Verge (verge_detect.go).
	ForeignProxy ForeignProxy `json:"foreignProxy"`
	// CloseOnSwitch: selecting another member of a group closes the
	// connections through it (Settings.CloseOnSwitch).
	CloseOnSwitch bool `json:"closeOnSwitch"`
	// StrictMode is the stored strict mode (strict_mode.go); it is in
	// effect only while hx-pxy's own TUN is active.
	StrictMode StrictMode `json:"strictMode"`
	// Role is service or desktop proxy (role.go). In the service role
	// tun.enabled and systemProxy.enabled read false and tun.reason is
	// service_role; the stored switches come back with the desktop role.
	Role RoleStatus `json:"role"`
}

type TUNStatus struct {
	Enabled   bool   `json:"enabled"`
	Available bool   `json:"available"`
	Reason    string `json:"reason"`
	// BypassReason is why the TUN bypass routes cannot be kept, such as
	// no_capability; empty when they are kept or none are configured.
	BypassReason string `json:"bypassReason"`
	// Active is the fact behind Enabled (the switch): the data plane runs,
	// its document turns the TUN on and the device is up. ActiveReason is
	// a TUNActive* code when Enabled but not Active, else empty.
	Active       bool   `json:"active"`
	ActiveReason string `json:"activeReason"`
}

type SystemProxyStatus struct {
	Enabled bool `json:"enabled"`
	// Applied: the desktop's current proxy reads back as the client mixed
	// port; false when Enabled is false or the read-back fails.
	Applied bool     `json:"applied"`
	Desktop string   `json:"desktop"`
	Bypass  []string `json:"bypass"`
	// Backends: every proxy store on the machine now, switch on or off.
	Backends []sysproxy.BackendValue `json:"backends"`
}

// StatusPorts: mixed, socks and http are the ports the running data plane
// serves, which differ from the stored ones when another process held a
// configured port (it moved to the next free one); Configured keeps the
// stored ones.
type StatusPorts struct {
	Mixed         int             `json:"mixed"`
	Socks         int             `json:"socks"`
	HTTP          int             `json:"http"`
	Probe         int             `json:"probe"`
	Fetch         int             `json:"fetch"`
	Diagnose      int             `json:"diagnose"`
	SharedInbound int             `json:"sharedInbound"`
	Entry         int             `json:"entry"`
	Configured    ConfiguredPorts `json:"configured"`
}

// ConfiguredPorts are the client ports as stored in the settings.
type ConfiguredPorts struct {
	Mixed int `json:"mixed"`
	Socks int `json:"socks"`
	HTTP  int `json:"http"`
}

func (s *Service) Status(ctx context.Context) (Status, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return Status{}, err
	}
	stored := settings
	if !settings.desktop() {
		settings.TUN, settings.SystemProxy = false, false
	}
	status := Status{
		Revision:    s.revision.Load(),
		Mode:        settings.Mode,
		TUN:         TUNStatus{Enabled: settings.TUN, Available: true},
		TUNBypass:   settings.TUNBypass.lists(),
		SystemProxy: SystemProxyStatus{Enabled: settings.SystemProxy, Desktop: "env", Bypass: []string{}},
		Ports: StatusPorts{Mixed: settings.Ports.Mixed, Socks: settings.Ports.Socks, HTTP: settings.Ports.HTTP,
			Probe: settings.Ports.Probe, Fetch: settings.Ports.Fetch, Diagnose: settings.Ports.Diagnose,
			Configured: ConfiguredPorts{Mixed: settings.Ports.Mixed, Socks: settings.Ports.Socks, HTTP: settings.Ports.HTTP}},
		ActiveProfile: settings.ActiveProfile,
		ForeignTUN:    []string{},
		ForeignProxy:  ForeignProxy{Processes: []ForeignProcess{}, TUN: []string{}},
		CloseOnSwitch: settings.CloseOnSwitch,
		StrictMode:    settings.StrictMode,
	}
	if s.systemProxy != nil {
		status.SystemProxy.Desktop = s.systemProxy.Desktop()
		status.SystemProxy.Bypass = append(status.SystemProxy.Bypass, s.systemProxy.Bypass()...)
		status.SystemProxy.Applied = s.systemProxyApplied(ctx, settings)
		status.SystemProxy.Backends = append([]sysproxy.BackendValue{}, s.systemProxy.ReadAll(ctx)...)
	}
	if s.staticPorts != nil {
		status.Ports.SharedInbound, status.Ports.Entry = s.staticPorts(ctx)
	}
	if s.dataplane != nil {
		status.Dataplane = s.dataplane.ClientStatus()
		if bound := status.Dataplane.Ports; bound.Known {
			status.Ports.Mixed, status.Ports.Socks, status.Ports.HTTP = bound.Mixed, bound.Socks, bound.HTTP
		}
		availability := s.dataplane.TUNAvailability(ctx)
		status.TUN.Available = availability.Available
		status.TUN.Reason = availability.Reason
		status.TUN.BypassReason = availability.BypassReason
		status.ForeignTUN = append(status.ForeignTUN, availability.Foreign...)
	}
	status.TUN.Active, status.TUN.ActiveReason = tunActive(settings.TUN, s.dataplane != nil, status.Dataplane)
	status.ForeignProxy = s.detectForeignProxy(ctx, status.ForeignTUN)
	status.Role = roleStatus(stored, status.ForeignProxy)
	if status.Role.Current == RoleService {
		status.TUN.Available, status.TUN.Reason = false, TUNReasonServiceRole
	}
	return status, nil
}

// ClientDocument is what the data plane compiler merges with the control
// plane's own document: the active profile through every layer, plus the
// client overrides.
func (s *Service) ClientDocument(ctx context.Context) (Document, error) {
	candidate, err := s.loadCandidate(ctx)
	if err != nil {
		return Document{}, err
	}
	return candidate.compose(ctx)
}

// candidate is the full input of one compile; writes edit a copy, validate
// it, and only then persist.
type candidate struct {
	settings      Settings
	profile       *Profile
	profileLayers map[Kind]string
	globalLayers  map[Kind]string
	// classGroups are the automatic IP audit groups (ip_audit_classes.go)
	classGroups []classGroup
}

func (s *Service) loadCandidate(ctx context.Context) (candidate, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return candidate{}, err
	}
	result := candidate{settings: settings, profileLayers: map[Kind]string{}, classGroups: s.classGroups(ctx)}
	if result.globalLayers, err = s.layers(ctx, ScopeGlobal); err != nil {
		return candidate{}, err
	}
	if settings.ActiveProfile == "" {
		return result, nil
	}
	profile, err := s.profile(ctx, settings.ActiveProfile)
	if errors.Is(err, ErrNotFound) {
		return result, nil
	}
	if err != nil {
		return candidate{}, err
	}
	result.profile = &profile
	if result.profileLayers, err = s.layers(ctx, profile.ID); err != nil {
		return candidate{}, err
	}
	return result, nil
}

func (c candidate) compose(ctx context.Context) (Document, error) {
	input := ComposeInput{ProfileLayers: c.profileLayers, GlobalLayers: c.globalLayers, ClientSettings: c.settings}
	if c.profile != nil {
		input.ProfileName = c.profile.Name
		input.Content = c.profile.Content
	} else {
		input.ProfileLayers = nil
	}
	document, err := Compose(ctx, input)
	if err != nil {
		return Document{}, err
	}
	addClassGroups(document.Config, c.classGroups)
	return document, nil
}

func (s *Service) layers(ctx context.Context, scope string) (map[Kind]string, error) {
	records, err := s.repository.ListClientEnhancements(ctx, scope)
	if err != nil {
		return nil, err
	}
	layers := make(map[Kind]string, len(records))
	for _, record := range records {
		layers[Kind(record.Kind)] = record.Content
	}
	return layers, nil
}

/*
commit validates a candidate, persists it, and applies it. A failed apply
runs revert and re-applies the previous state, so the store never keeps a
change the data plane refused. A missing data plane binary keeps the
change: the status reports the apply error instead.

Once persisted, the change is a transaction the caller cannot abort: apply,
revert and re-apply run on a context detached from the request, so a client
that times out (the GUI gives up at 15 s) never leaves the store holding a
change the data plane refused (2026-12-28 incident, mode stuck at global).
.agents/notes/implemented/bug-fix/2026-12-28-apply-outlives-caller.md
*/
func (s *Service) commit(ctx context.Context, next candidate, applies bool, persist, revert func(context.Context) error) error {
	document, err := next.compose(ctx)
	if err != nil {
		return err
	}
	if applies && s.dataplane != nil {
		if err := s.dataplane.ValidateClient(ctx, document); err != nil {
			return compileFailed(err)
		}
	}
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), commitTimeout)
	defer cancel()
	if err := persist(work); err != nil {
		return err
	}
	if applies {
		if err := s.apply(work, next.settings.ActiveProfile); err != nil && !errors.Is(err, ErrDataplaneUnavailable) {
			return s.undo(ctx, revert, err)
		}
	}
	s.bump()
	return nil
}

// commitTimeout bounds one apply; revertTimeout bounds the undo, which gets
// its own budget so a slow failed apply cannot starve it.
const (
	commitTimeout = 60 * time.Second
	revertTimeout = 30 * time.Second
)

// undo restores the persisted state and re-applies it after a failed apply.
// It answers the apply failure; when the undo itself fails the store and the
// data plane may disagree, so the answer says so instead of hiding it.
func (s *Service) undo(ctx context.Context, revert func(context.Context) error, cause error) error {
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), revertTimeout)
	defer cancel()
	if err := revert(work); err != nil {
		s.logger.Error("revert client change failed", "component", "clientprofile", "error", err)
		s.bump()
		return compileFailed(fmt.Errorf("apply failed: %v; restoring the previous settings also failed: %w", cause, err))
	}
	if err := s.apply(work, ""); err != nil {
		s.logger.Error("re-apply after failed client change failed", "component", "clientprofile", "error", err)
		return compileFailed(fmt.Errorf("apply failed: %v; previous settings restored but re-applying them failed: %w", cause, err))
	}
	return compileFailed(fmt.Errorf("apply failed, previous settings restored: %w", cause))
}

// apply applies the data plane and restores the remembered selections of
// the active profile; profileID empty reads the active profile.
func (s *Service) apply(ctx context.Context, profileID string) error {
	if s.dataplane == nil {
		return nil
	}
	if err := s.dataplane.ApplyClient(ctx); err != nil {
		return err
	}
	// a new document may change the group graph, and the event streams carry the groups (groups.delta)
	defer s.events.notifyGroups()
	if profileID == "" {
		settings, err := s.Settings(ctx)
		if err != nil {
			return nil
		}
		profileID = settings.ActiveProfile
	}
	if profileID == "" {
		return nil
	}
	selections, err := s.repository.ListClientSelections(ctx, profileID)
	if err != nil {
		s.logger.Warn("load client selections failed", "component", "clientprofile", "error", err)
		return nil
	}
	for _, selection := range selections {
		// A group or member the new document no longer has is skipped.
		_ = s.dataplane.SelectProxy(ctx, selection.GroupName, selection.Now)
	}
	return nil
}

func newProfileID() string {
	var data [6]byte
	if _, err := rand.Read(data[:]); err != nil {
		return fmt.Sprintf("p_%x", time.Now().UnixNano())
	}
	return "p_" + hex.EncodeToString(data[:])
}
