package portforward

import (
	"context"
	"fmt"
	"time"
)

// maxAdoptUnits bounds one adoption request.
const maxAdoptUnits = 32

// portFreeTimeout bounds the wait for a stopped ssh to free its port.
const portFreeTimeout = 5 * time.Second

// ScanSystemd lists the user units that run an ssh local forward and that
// no forward adopted yet. A unit hx-pxy cannot reproduce, or whose local
// address another forward holds, comes back with Supported false.
func (s *Service) ScanSystemd(ctx context.Context) ([]Candidate, error) {
	if s.units == nil {
		return []Candidate{}, nil
	}
	candidates, err := s.units.Scan(ctx)
	if err != nil {
		return nil, err
	}
	forwards, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Candidate, 0, len(candidates))
	for _, candidate := range candidates {
		if adoptedBy(forwards, candidate.Unit) != nil {
			continue
		}
		s.check(&candidate, forwards)
		out = append(out, candidate)
	}
	return out, nil
}

func (s *Service) check(candidate *Candidate, forwards []View) {
	if !candidate.Supported {
		return
	}
	if _, err := candidate.input(true).normalize(); err != nil {
		candidate.Supported, candidate.Reason = false, err.Error()
		return
	}
	for _, forward := range forwards {
		if forward.LocalHost == candidate.LocalHost && forward.LocalPort == candidate.LocalPort {
			candidate.Supported = false
			candidate.Reason = fmt.Sprintf("local address already forwarded by %q", forward.Name)
			return
		}
	}
}

func adoptedBy(forwards []View, unit string) *View {
	for index := range forwards {
		if forwards[index].AdoptedUnit == unit {
			return &forwards[index]
		}
	}
	return nil
}

// AdoptResult is the outcome for one unit.
type AdoptResult struct {
	Unit      string `json:"unit"`
	OK        bool   `json:"ok"`
	ForwardID string `json:"forwardId,omitempty"`
	Error     string `json:"error,omitempty"`
	// RolledBack: the unit was handed back its port after a failure.
	RolledBack bool `json:"rolledBack,omitempty"`
}

// AdoptSystemd takes over the given units one by one: reserve the local
// address in a disabled forward, stop the unit (so the port is never bound
// twice), enable the forward, wait until hx-pxyd reports it running, then
// `systemctl --user disable --now` the unit. Any failure deletes the forward
// and starts the unit again. Unit files are never changed.
func (s *Service) AdoptSystemd(ctx context.Context, units []string) ([]AdoptResult, error) {
	if s.units == nil {
		return nil, fmt.Errorf("%w: systemd import is not available", ErrInvalid)
	}
	if len(units) == 0 || len(units) > maxAdoptUnits {
		return nil, fmt.Errorf("%w: units must list 1-%d unit names", ErrInvalid, maxAdoptUnits)
	}
	// A client that hangs up must not leave a unit stopped and its port
	// unbound: every step is bounded on its own (systemctl, waitRunning).
	ctx = context.WithoutCancel(ctx)
	results := make([]AdoptResult, 0, len(units))
	for _, unit := range units {
		results = append(results, s.adoptOne(ctx, unit))
	}
	return results, nil
}

func (s *Service) adoptOne(ctx context.Context, unit string) AdoptResult {
	result := AdoptResult{Unit: unit}
	candidate, err := s.units.Candidate(ctx, unit)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	forwards, err := s.List(ctx)
	if err != nil {
		result.Error = err.Error()
		return result
	}
	if adoptedBy(forwards, unit) != nil {
		result.Error = "unit already adopted"
		return result
	}
	s.check(&candidate, forwards)
	if !candidate.Supported {
		result.Error = candidate.Reason
		return result
	}

	s.mu.Lock()
	view, err := s.createLocked(ctx, candidate.input(false), unit)
	s.mu.Unlock()
	if err != nil {
		result.Error = err.Error()
		return result
	}
	result.ForwardID = view.ID
	rollback := func(cause error) AdoptResult {
		s.mu.Lock()
		_ = s.repository.DeletePortForward(ctx, view.ID)
		_ = s.syncLocked(ctx)
		s.mu.Unlock()
		if candidate.Active {
			s.waitPortFree(ctx, view.Forward)
			if _, err := s.units.Systemctl(ctx, "start", unit); err != nil {
				s.logger.Error("restart unit after failed adoption", "component", "portforward", "unit", unit, "error", err)
			}
		}
		result.OK, result.ForwardID, result.RolledBack = false, "", true
		result.Error = cause.Error()
		return result
	}
	if candidate.Active {
		if _, err := s.units.Systemctl(ctx, "stop", unit); err != nil {
			return rollback(err)
		}
		s.waitPortFree(ctx, view.Forward)
	}
	s.mu.Lock()
	_, err = s.setEnabledLocked(ctx, view.Forward, true, unit)
	s.mu.Unlock()
	if err != nil {
		return rollback(err)
	}
	if err := s.waitRunning(ctx, view.ID, s.adoptReady); err != nil {
		return rollback(err)
	}
	if _, err := s.units.Systemctl(ctx, "disable", "--now", unit); err != nil {
		return rollback(err)
	}
	s.logger.Info("adopted systemd port forward", "component", "portforward", "unit", unit, "forward_id", view.ID)
	result.OK = true
	return result
}

// ReleaseSystemd undoes an adoption: it stops the forward, runs
// `systemctl --user enable --now` on the unit it came from, and deletes the
// forward once the unit started. A unit that fails to start gets the
// forward back.
func (s *Service) ReleaseSystemd(ctx context.Context, id string) error {
	if s.units == nil {
		return fmt.Errorf("%w: systemd import is not available", ErrInvalid)
	}
	ctx = context.WithoutCancel(ctx)
	view, err := s.Get(ctx, id)
	if err != nil {
		return err
	}
	if view.AdoptedUnit == "" {
		return fmt.Errorf("%w: the forward was not adopted from a systemd unit", ErrInvalid)
	}
	wasEnabled := view.Enabled
	s.mu.Lock()
	forward, err := s.setEnabledLocked(ctx, view.Forward, false, view.AdoptedUnit)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.waitPortFree(ctx, forward)
	if _, err := s.units.Systemctl(ctx, "enable", "--now", view.AdoptedUnit); err != nil {
		s.mu.Lock()
		_, _ = s.setEnabledLocked(ctx, forward, wasEnabled, view.AdoptedUnit)
		s.mu.Unlock()
		return fmt.Errorf("hand the port back to %s: %w", view.AdoptedUnit, err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.repository.DeletePortForward(ctx, id); err != nil {
		return mapStoreError(err)
	}
	return s.syncLocked(ctx)
}

// waitPortFree waits until nothing accepts on the forward's local address.
func (s *Service) waitPortFree(ctx context.Context, forward Forward) {
	deadline := time.Now().Add(portFreeTimeout)
	for time.Now().Before(deadline) && ctx.Err() == nil && dialable(forward.LocalAddress()) {
		select {
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}
