package portforward

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// Repository is the store surface of the service.
type Repository interface {
	ListPortForwards(context.Context) ([]store.PortForwardRecord, error)
	GetPortForward(context.Context, string) (store.PortForwardRecord, error)
	CreatePortForward(context.Context, store.PortForwardRecord) error
	UpdatePortForward(context.Context, store.PortForwardRecord) error
	DeletePortForward(context.Context, string) error
}

// Service is the port forward application service. Writes, and the
// supervisor Sync that follows each one, are serialized by mu.
type Service struct {
	repository Repository
	supervisor *Supervisor
	units      *Units
	events     *broadcaster
	logger     *slog.Logger
	now        func() time.Time
	// adoptReady bounds how long adoption waits for the new ssh to run.
	adoptReady time.Duration

	mu sync.Mutex
}

type config struct {
	command string
	backoff Backoff
	logger  *slog.Logger
	units   *Units
	now     func() time.Time
	ready   time.Duration
	state   string
	marker  string
}

type Option func(*config)

// WithSSHCommand sets the ssh client executable (default "ssh").
func WithSSHCommand(command string) Option  { return func(c *config) { c.command = command } }
func WithBackoff(backoff Backoff) Option    { return func(c *config) { c.backoff = backoff } }
func WithLogger(logger *slog.Logger) Option { return func(c *config) { c.logger = logger } }
func WithClock(now func() time.Time) Option { return func(c *config) { c.now = now } }

// WithUnits turns on the systemd user unit import; without it the scan
// finds nothing.
func WithUnits(units *Units) Option { return func(c *config) { c.units = units } }

// WithStateDirectory keeps a record and the stderr of each ssh in dir, so
// ssh outlives a daemon restart or update and the next daemon adopts it
// (Linux only; elsewhere ssh stops with the daemon as before).
func WithStateDirectory(dir string) Option { return func(c *config) { c.state = dir } }

// WithStopOnExitMarker names the file whose presence at shutdown stops every
// ssh instead of leaving it for the next daemon (the tray's quit).
func WithStopOnExitMarker(path string) Option { return func(c *config) { c.marker = path } }

// WithAdoptTimeout bounds the wait for an adopted forward to run.
func WithAdoptTimeout(timeout time.Duration) Option { return func(c *config) { c.ready = timeout } }

/*
端口映射由守护进程托管 ssh -N -L, 可接管 systemd 用户单元
.agents/notes/implemented/feature/2026-12-22-port-forwards-backend.md
*/
func NewService(repository Repository, options ...Option) (*Service, error) {
	if repository == nil {
		return nil, errors.New("port forward repository is required")
	}
	cfg := config{command: "ssh", backoff: DefaultBackoff, logger: slog.Default(), now: time.Now, ready: 20 * time.Second}
	for _, option := range options {
		option(&cfg)
	}
	service := &Service{
		repository: repository, units: cfg.units, events: newBroadcaster(),
		logger: cfg.logger, now: cfg.now, adoptReady: cfg.ready,
	}
	service.supervisor = NewSupervisor(cfg.command, cfg.backoff, cfg.logger, service.events.notify)
	service.supervisor.persistIn(cfg.state, cfg.marker)
	return service, nil
}

// Subscribe opens change signals for one event stream.
func (s *Service) Subscribe() (*Subscription, error) { return s.events.subscribe() }

// Run loads the stored forwards and supervises them until ctx ends. A
// failed load is logged, not returned: the daemon's background tasks stop
// the process when one returns, and forwards are not worth that; the next
// write syncs again.
func (s *Service) Run(ctx context.Context) error {
	s.mu.Lock()
	err := s.syncLocked(ctx)
	s.mu.Unlock()
	if err != nil {
		s.logger.Error("load port forwards failed", "component", "portforward", "error", err)
	}
	return s.supervisor.Run(ctx)
}

func (s *Service) syncLocked(ctx context.Context) error {
	records, err := s.repository.ListPortForwards(ctx)
	if err != nil {
		return err
	}
	forwards := make([]Forward, len(records))
	for index, record := range records {
		forwards[index] = fromRecord(record)
	}
	s.supervisor.Sync(forwards)
	return nil
}

// List returns every forward with its status.
func (s *Service) List(ctx context.Context) ([]View, error) {
	records, err := s.repository.ListPortForwards(ctx)
	if err != nil {
		return nil, err
	}
	views := make([]View, len(records))
	for index, record := range records {
		views[index] = s.view(fromRecord(record))
	}
	return views, nil
}

// Get returns one forward with its status.
func (s *Service) Get(ctx context.Context, id string) (View, error) {
	record, err := s.repository.GetPortForward(ctx, id)
	if err != nil {
		return View{}, mapStoreError(err)
	}
	return s.view(fromRecord(record)), nil
}

func (s *Service) view(forward Forward) View {
	status := Status{State: StateStopped}
	if forward.Enabled {
		if live, ok := s.supervisor.Status(forward.ID); ok {
			status = live
		}
	}
	return View{Forward: forward, LocalAddress: forward.LocalAddress(), Status: status}
}

// Create stores a forward and starts it when enabled.
func (s *Service) Create(ctx context.Context, input Input) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.createLocked(ctx, input, "")
}

func (s *Service) createLocked(ctx context.Context, input Input, adoptedUnit string) (View, error) {
	normalized, err := input.normalize()
	if err != nil {
		return View{}, err
	}
	existing, err := s.repository.ListPortForwards(ctx)
	if err != nil {
		return View{}, err
	}
	if len(existing) >= MaxForwards {
		return View{}, fmt.Errorf("%w: at most %d", ErrTooMany, MaxForwards)
	}
	now := s.now().UTC()
	forward := Forward{
		ID: newID(), Name: normalized.Name, Target: normalized.Target, Identity: normalized.Identity,
		LocalHost: normalized.LocalHost, LocalPort: normalized.LocalPort,
		RemoteHost: normalized.RemoteHost, RemotePort: normalized.RemotePort,
		Enabled: normalized.Enabled == nil || *normalized.Enabled, Note: normalized.Note,
		AdoptedUnit: adoptedUnit, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.repository.CreatePortForward(ctx, toRecord(forward)); err != nil {
		return View{}, mapStoreError(err)
	}
	if err := s.syncLocked(ctx); err != nil {
		return View{}, err
	}
	return s.view(forward), nil
}

// Update replaces a forward; ssh restarts when its command line changed.
func (s *Service) Update(ctx context.Context, id string, input Input) (View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, err := s.repository.GetPortForward(ctx, id)
	if err != nil {
		return View{}, mapStoreError(err)
	}
	forward := fromRecord(record)
	if input.Enabled == nil {
		enabled := forward.Enabled
		input.Enabled = &enabled
	}
	normalized, err := input.normalize()
	if err != nil {
		return View{}, err
	}
	forward.Name, forward.Target, forward.Identity = normalized.Name, normalized.Target, normalized.Identity
	forward.LocalHost, forward.LocalPort = normalized.LocalHost, normalized.LocalPort
	forward.RemoteHost, forward.RemotePort = normalized.RemoteHost, normalized.RemotePort
	forward.Enabled, forward.Note = *normalized.Enabled, normalized.Note
	forward.UpdatedAt = s.now().UTC()
	if err := s.repository.UpdatePortForward(ctx, toRecord(forward)); err != nil {
		return View{}, mapStoreError(err)
	}
	if err := s.syncLocked(ctx); err != nil {
		return View{}, err
	}
	return s.view(forward), nil
}

// setEnabled flips one forward and resyncs; adopt and release use it.
func (s *Service) setEnabledLocked(ctx context.Context, forward Forward, enabled bool, adoptedUnit string) (Forward, error) {
	forward.Enabled, forward.AdoptedUnit, forward.UpdatedAt = enabled, adoptedUnit, s.now().UTC()
	if err := s.repository.UpdatePortForward(ctx, toRecord(forward)); err != nil {
		return forward, mapStoreError(err)
	}
	return forward, s.syncLocked(ctx)
}

// Delete removes a forward and stops its ssh.
func (s *Service) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.repository.DeletePortForward(ctx, id); err != nil {
		return mapStoreError(err)
	}
	return s.syncLocked(ctx)
}

// Restart restarts an enabled forward's ssh at once.
func (s *Service) Restart(ctx context.Context, id string) (View, error) {
	view, err := s.Get(ctx, id)
	if err != nil {
		return View{}, err
	}
	if !view.Enabled {
		return View{}, fmt.Errorf("%w: the forward is disabled", ErrInvalid)
	}
	s.supervisor.Restart(id)
	return s.Get(ctx, id)
}

// waitRunning waits until the forward runs, its ssh fails, or timeout.
func (s *Service) waitRunning(ctx context.Context, id string, timeout time.Duration) error {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	poll := time.NewTicker(100 * time.Millisecond)
	defer poll.Stop()
	for {
		status, ok := s.supervisor.Status(id)
		switch {
		case !ok:
			return fmt.Errorf("forward %s is not enabled", id)
		case status.State == StateRunning:
			return nil
		case status.State == StateFailed:
			return fmt.Errorf("ssh failed: %s", status.LastError)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("ssh not running after %s: %s", timeout, status.LastError)
		case <-poll.C:
		}
	}
}

func mapStoreError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, store.ErrConflict):
		return ErrPortTaken
	default:
		return err
	}
}

func newID() string {
	buffer := make([]byte, 8)
	_, _ = rand.Read(buffer)
	return "pf_" + hex.EncodeToString(buffer)
}

func fromRecord(record store.PortForwardRecord) Forward {
	return Forward{
		ID: record.ID, Name: record.Name, Target: record.Target, Identity: record.Identity,
		LocalHost: record.LocalHost, LocalPort: record.LocalPort, RemoteHost: record.RemoteHost,
		RemotePort: record.RemotePort, Enabled: record.Enabled, Note: record.Note,
		AdoptedUnit: record.AdoptedUnit, CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt,
	}
}

func toRecord(forward Forward) store.PortForwardRecord {
	return store.PortForwardRecord{
		ID: forward.ID, Name: forward.Name, Target: forward.Target, Identity: forward.Identity,
		LocalHost: forward.LocalHost, LocalPort: forward.LocalPort, RemoteHost: forward.RemoteHost,
		RemotePort: forward.RemotePort, Enabled: forward.Enabled, Note: forward.Note,
		AdoptedUnit: forward.AdoptedUnit, CreatedAt: forward.CreatedAt, UpdatedAt: forward.UpdatedAt,
	}
}
