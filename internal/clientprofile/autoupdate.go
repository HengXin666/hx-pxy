package clientprofile

import (
	"context"
	"time"
)

// AutoUpdateInterval is how often RunAutoUpdate looks for due profiles.
const AutoUpdateInterval = time.Minute

// RunAutoUpdate refreshes remote profiles whose autoUpdateMinutes elapsed,
// one at a time, until ctx ends. A failed refresh keeps the previous content
// and is retried on the profile's next interval, not in a tight loop.
func (s *Service) RunAutoUpdate(ctx context.Context) error {
	ticker := time.NewTicker(AutoUpdateInterval)
	defer ticker.Stop()
	attempted := make(map[string]time.Time)
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			s.refreshDue(ctx, attempted)
		}
	}
}

func (s *Service) refreshDue(ctx context.Context, attempted map[string]time.Time) {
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
		last := profile.UpdatedAt
		if tried := attempted[profile.ID]; tried.After(last) {
			last = tried
		}
		if now.Sub(last) < interval {
			continue
		}
		attempted[profile.ID] = now
		view, err := s.RefreshProfile(ctx, profile.ID, nil)
		if err != nil {
			s.logger.Warn("client profile auto update failed", "component", "clientprofile", "profile", profile.ID, "error", err)
		} else if view.LastError != "" {
			s.logger.Warn("client profile auto update kept previous content", "component", "clientprofile", "profile", profile.ID, "reason", view.LastError)
		}
	}
}
