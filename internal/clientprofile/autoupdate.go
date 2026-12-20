package clientprofile

import (
	"context"
	"time"
)

// AutoUpdateInterval is how often RunAutoUpdate looks for due profiles.
const AutoUpdateInterval = time.Minute

// autoUpdateState is RunAutoUpdate's memory of its own attempts, owned by
// that one goroutine.
type autoUpdateState struct {
	attempted map[string]time.Time
	failures  map[string]int
}

func newAutoUpdateState() *autoUpdateState {
	return &autoUpdateState{attempted: map[string]time.Time{}, failures: map[string]int{}}
}

// RunAutoUpdate refreshes remote profiles whose autoUpdateMinutes elapsed,
// one at a time, until ctx ends. A failed refresh keeps the previous content
// and is retried after 1, 5 and 15 minutes (never later than the profile's
// interval), then on the interval; a success returns to the interval.
func (s *Service) RunAutoUpdate(ctx context.Context) error {
	ticker := time.NewTicker(AutoUpdateInterval)
	defer ticker.Stop()
	state := newAutoUpdateState()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.refreshDue(ctx, state)
		}
	}
}

func (s *Service) refreshDue(ctx context.Context, state *autoUpdateState) {
	profiles, err := s.profiles(ctx)
	if err != nil {
		s.logger.Warn("list client profiles for auto update failed", "component", "clientprofile", "error", err)
		return
	}
	now := s.now()
	for _, profile := range profiles {
		if ctx.Err() != nil {
			return
		}
		if profile.Type != ProfileRemote || profile.AutoUpdateMinutes <= 0 {
			continue
		}
		interval := time.Duration(profile.AutoUpdateMinutes) * time.Minute
		due := profile.UpdatedAt.Add(interval)
		if tried, ok := state.attempted[profile.ID]; ok && tried.After(profile.UpdatedAt) {
			due = tried.Add(retryDelay(state.failures[profile.ID], interval))
		}
		if now.Before(due) {
			continue
		}
		state.attempted[profile.ID] = now
		view, err := s.RefreshProfile(ctx, profile.ID, nil)
		switch {
		case err != nil:
			state.failures[profile.ID]++
			s.logger.Warn("client profile auto update failed", "component", "clientprofile", "profile", profile.ID,
				"error", err, "failures", state.failures[profile.ID])
		case view.LastError != "":
			state.failures[profile.ID]++
			s.logger.Warn("client profile auto update kept previous content", "component", "clientprofile", "profile", profile.ID,
				"reason", view.LastError, "failures", state.failures[profile.ID])
		default:
			delete(state.failures, profile.ID)
		}
	}
}
