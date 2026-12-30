package clientprofile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// ProfileView is one item of GET /profiles; the URL leaves masked.
type ProfileView struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Type              string    `json:"type"`
	URLMasked         string    `json:"urlMasked"`
	UpdatedAt         time.Time `json:"updatedAt"`
	AutoUpdateMinutes int       `json:"autoUpdateMinutes"`
	Usage             *Usage    `json:"usage"`
	LastError         string    `json:"lastError"`
	// NextUpdateAt is when the interval makes the next automatic update
	// due; nil when the profile is local or does not update itself. After
	// a failure the retry (1, 5, 15 minutes) can come sooner.
	NextUpdateAt *time.Time `json:"nextUpdateAt"`
	// SourceFormat is "clash", or the node list format the profile was
	// converted from (convert.go): uri-list, base64-uri-list, sing-box-json,
	// clash-proxies.
	SourceFormat string `json:"sourceFormat"`
}

type ProfileList struct {
	Active string        `json:"active"`
	Items  []ProfileView `json:"items"`
}

type CreateProfileRequest struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	URL     string `json:"url"`
	Content string `json:"content"`
	// AutoUpdateMinutes left out: the server's Profile-Update-Interval,
	// else DefaultAutoUpdateMinutes for a remote profile; 0 turns it off.
	AutoUpdateMinutes *int `json:"autoUpdateMinutes"`
}

// DefaultAutoUpdateMinutes is a new remote profile's interval when neither
// the request nor the subscription server gives one.
const DefaultAutoUpdateMinutes = 1440

type UpdateProfileRequest struct {
	Name              *string `json:"name"`
	URL               *string `json:"url"`
	Content           *string `json:"content"`
	AutoUpdateMinutes *int    `json:"autoUpdateMinutes"`
}

const maxProfileNameLength = 128

func (s *Service) ListProfiles(ctx context.Context) (ProfileList, error) {
	settings, err := s.Settings(ctx)
	if err != nil {
		return ProfileList{}, err
	}
	profiles, err := s.profiles(ctx)
	if err != nil {
		return ProfileList{}, err
	}
	result := ProfileList{Active: settings.ActiveProfile, Items: make([]ProfileView, 0, len(profiles))}
	for _, profile := range profiles {
		result.Items = append(result.Items, viewOf(profile))
	}
	return result, nil
}

// CreateProfile stores a new profile. The first one, while nothing is
// active, is activated too: a person who pasted a subscription wants to use
// it, not find a second button (autopick.go then moves it off a dead node).
// An activation that fails leaves the profile stored and inactive.
func (s *Service) CreateProfile(ctx context.Context, request CreateProfileRequest, expected *uint64) (ProfileView, error) {
	view, err := s.createProfile(ctx, request, expected)
	if err != nil {
		return view, err
	}
	if settings, err := s.Settings(ctx); err == nil && settings.ActiveProfile == "" {
		if err := s.ActivateProfile(ctx, view.ID, nil); err != nil {
			s.logger.Warn("activate the first profile failed", "component", "clientprofile", "error", err)
		}
	}
	return view, nil
}

func (s *Service) createProfile(ctx context.Context, request CreateProfileRequest, expected *uint64) (ProfileView, error) {
	name := strings.TrimSpace(request.Name)
	if len(name) > maxProfileNameLength {
		return ProfileView{}, fmt.Errorf("%w: name is at most %d bytes", ErrInvalid, maxProfileNameLength)
	}
	if request.AutoUpdateMinutes != nil && *request.AutoUpdateMinutes < 0 {
		return ProfileView{}, fmt.Errorf("%w: autoUpdateMinutes must not be negative", ErrInvalid)
	}
	profile := Profile{ID: newProfileID(), Name: name, Type: ProfileType(request.Type), UpdatedAt: s.now().UTC()}
	switch profile.Type {
	case ProfileRemote:
		if err := validateProfileURL(request.URL); err != nil {
			return ProfileView{}, err
		}
		profile.URL = strings.TrimSpace(request.URL)
		fetched, err := s.fetch(ctx, profile.URL)
		if err != nil {
			return ProfileView{}, err
		}
		profile.Content, profile.Usage = fetched.Content, fetched.Usage
		// An empty name and interval take what the server suggests, as
		// Clash Verge Rev does (profile_hints.go).
		if profile.Name == "" {
			profile.Name = firstNonEmpty(fetched.Title, hostName(profile.URL))
		}
		profile.AutoUpdateMinutes = DefaultAutoUpdateMinutes
		if fetched.UpdateHours > 0 {
			profile.AutoUpdateMinutes = fetched.UpdateHours * 60
		}
	case ProfileLocal:
		if name == "" {
			return ProfileView{}, fmt.Errorf("%w: name is required for a local profile", ErrInvalid)
		}
		profile.Content = []byte(request.Content)
	default:
		return ProfileView{}, fmt.Errorf("%w: type must be remote or local", ErrInvalid)
	}
	if request.AutoUpdateMinutes != nil {
		profile.AutoUpdateMinutes = *request.AutoUpdateMinutes
	}
	if profile.Name == "" {
		return ProfileView{}, fmt.Errorf("%w: name is required", ErrInvalid)
	}
	content, err := s.prepareContent(profile.Content)
	if err != nil {
		return ProfileView{}, err
	}
	profile.Content = content
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return ProfileView{}, err
	}
	existing, err := s.profiles(ctx)
	if err != nil {
		return ProfileView{}, err
	}
	profile.Position = len(existing)
	if err := s.putProfile(ctx, profile); err != nil {
		return ProfileView{}, err
	}
	s.bump()
	return viewOf(profile), nil
}

func (s *Service) UpdateProfile(ctx context.Context, id string, request UpdateProfileRequest, expected *uint64) (ProfileView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return ProfileView{}, err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return ProfileView{}, err
	}
	previous, err := s.profile(ctx, id)
	if err != nil {
		return ProfileView{}, err
	}
	next := previous
	next.Content = append([]byte(nil), previous.Content...)
	if request.Name != nil {
		name := strings.TrimSpace(*request.Name)
		if name == "" || len(name) > maxProfileNameLength {
			return ProfileView{}, fmt.Errorf("%w: name is required (at most %d bytes)", ErrInvalid, maxProfileNameLength)
		}
		next.Name = name
	}
	if request.URL != nil {
		if next.Type != ProfileRemote {
			return ProfileView{}, fmt.Errorf("%w: only a remote profile has a url", ErrInvalid)
		}
		if err := validateProfileURL(*request.URL); err != nil {
			return ProfileView{}, err
		}
		next.URL = strings.TrimSpace(*request.URL)
	}
	if request.AutoUpdateMinutes != nil {
		if *request.AutoUpdateMinutes < 0 {
			return ProfileView{}, fmt.Errorf("%w: autoUpdateMinutes must not be negative", ErrInvalid)
		}
		next.AutoUpdateMinutes = *request.AutoUpdateMinutes
	}
	contentChanged := false
	if request.Content != nil {
		if next.Type != ProfileLocal {
			return ProfileView{}, fmt.Errorf("%w: only a local profile takes content; refresh a remote one", ErrInvalid)
		}
		content, err := s.prepareContent([]byte(*request.Content))
		if err != nil {
			return ProfileView{}, err
		}
		next.Content = content
		next.UpdatedAt = s.now().UTC()
		contentChanged = true
	}
	active := current.settings.ActiveProfile == id
	candidate := current
	if active {
		candidate.profile = &next
	}
	err = s.commit(ctx, candidate, active && (contentChanged || request.Name != nil),
		func(ctx context.Context) error { return s.putProfile(ctx, next) },
		func(ctx context.Context) error { return s.putProfile(ctx, previous) })
	if err != nil {
		return ProfileView{}, err
	}
	return viewOf(next), nil
}

func (s *Service) DeleteProfile(ctx context.Context, id string, expected *uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return err
	}
	settings, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	if settings.ActiveProfile == id {
		return ErrProfileActive
	}
	if err := s.repository.DeleteClientProfile(ctx, id); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return ErrNotFound
		}
		return err
	}
	s.bump()
	return nil
}

// RefreshProfile downloads a remote profile again. A failed download keeps
// the previous content and records the reason in lastError.
func (s *Service) RefreshProfile(ctx context.Context, id string, expected *uint64) (ProfileView, error) {
	existing, err := s.profile(ctx, id)
	if err != nil {
		return ProfileView{}, err
	}
	if existing.Type != ProfileRemote {
		return ProfileView{}, fmt.Errorf("%w: only a remote profile can be refreshed", ErrInvalid)
	}
	if err := s.checkRevision(expected); err != nil {
		return ProfileView{}, err
	}
	// The download happens outside the write lock and outside any store
	// transaction (AGENTS.md §6).
	fetched, fetchErr := s.fetch(ctx, existing.URL)
	if fetchErr == nil {
		if content, err := s.prepareContent(fetched.Content); err != nil {
			fetchErr = fmt.Errorf("downloaded profile is not usable: %w", err)
		} else {
			fetched.Content = content
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return ProfileView{}, err
	}
	previous, err := s.profile(ctx, id)
	if err != nil {
		return ProfileView{}, err
	}
	next := previous
	if fetchErr != nil {
		next.LastError = fetchErr.Error()
		if err := s.putProfile(ctx, next); err != nil {
			return ProfileView{}, err
		}
		s.bump()
		return viewOf(next), nil
	}
	next.Content, next.Usage, next.LastError, next.UpdatedAt = fetched.Content, fetched.Usage, "", s.now().UTC()
	active := current.settings.ActiveProfile == id
	candidate := current
	if active {
		candidate.profile = &next
	}
	err = s.commit(ctx, candidate, active,
		func(ctx context.Context) error { return s.putProfile(ctx, next) },
		func(ctx context.Context) error {
			kept := previous
			kept.LastError = "refreshed profile failed to apply; previous content kept"
			return s.putProfile(ctx, kept)
		})
	var compileErr *CompileError
	if errors.As(err, &compileErr) {
		previous.LastError = compileErr.Error()
		if putErr := s.putProfile(ctx, previous); putErr != nil {
			return ProfileView{}, putErr
		}
		s.bump()
		return viewOf(previous), nil
	}
	if err != nil {
		return ProfileView{}, err
	}
	// a record of what changed, for the board; the refresh itself already succeeded
	if err := s.recordProfileChange(ctx, id, diffProfileNodes(previous.Content, next.Content, next.UpdatedAt)); err != nil {
		s.logger.Warn("record profile change failed", "component", "clientprofile", "error", err)
	}
	return viewOf(next), nil
}

// ActivateProfile switches the active profile; a document that cannot
// compile or apply leaves the previous profile active.
func (s *Service) ActivateProfile(ctx context.Context, id string, expected *uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.checkRevision(expected); err != nil {
		return err
	}
	current, err := s.loadCandidate(ctx)
	if err != nil {
		return err
	}
	profile, err := s.profile(ctx, id)
	if err != nil {
		return err
	}
	layers, err := s.layers(ctx, id)
	if err != nil {
		return err
	}
	next := current
	next.settings.ActiveProfile = id
	next.profile = &profile
	next.profileLayers = layers
	return s.commit(ctx, next, true,
		func(ctx context.Context) error { return s.saveSettings(ctx, next.settings) },
		func(ctx context.Context) error { return s.saveSettings(ctx, current.settings) })
}

// ProfileContent is the profile's original text as stored.
func (s *Service) ProfileContent(ctx context.Context, id string) ([]byte, error) {
	profile, err := s.profile(ctx, id)
	if err != nil {
		return nil, err
	}
	return profile.Content, nil
}

func (s *Service) profiles(ctx context.Context) ([]Profile, error) {
	records, err := s.repository.ListClientProfiles(ctx)
	if err != nil {
		return nil, err
	}
	profiles := make([]Profile, 0, len(records))
	for _, record := range records {
		profile, err := s.profileOf(record)
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, profile)
	}
	return profiles, nil
}

func (s *Service) profile(ctx context.Context, id string) (Profile, error) {
	record, err := s.repository.GetClientProfile(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return Profile{}, ErrNotFound
	}
	if err != nil {
		return Profile{}, err
	}
	return s.profileOf(record)
}

func (s *Service) profileOf(record store.ClientProfileRecord) (Profile, error) {
	profile := Profile{
		ID: record.ID, Name: record.Name, Type: ProfileType(record.Type), Content: record.Content,
		AutoUpdateMinutes: record.AutoUpdateMinutes, UpdatedAt: record.UpdatedAt, LastError: record.LastError,
		VergeUID: record.VergeUID, Position: record.Position,
	}
	if len(record.URLEncrypted) > 0 {
		plain, err := s.cipher.Open(record.URLEncrypted, []byte("client-profile-url:"+record.ID))
		if err != nil {
			return Profile{}, fmt.Errorf("decrypt client profile url: %w", err)
		}
		profile.URL = string(plain)
	}
	if record.UsageJSON != "" {
		var usage Usage
		if err := json.Unmarshal([]byte(record.UsageJSON), &usage); err == nil {
			profile.Usage = &usage
		}
	}
	return profile, nil
}

func (s *Service) putProfile(ctx context.Context, profile Profile) error {
	record := store.ClientProfileRecord{
		ID: profile.ID, Name: profile.Name, Type: string(profile.Type), Content: profile.Content,
		AutoUpdateMinutes: profile.AutoUpdateMinutes, LastError: profile.LastError, VergeUID: profile.VergeUID,
		Position: profile.Position, CreatedAt: s.now().UTC(), UpdatedAt: profile.UpdatedAt,
	}
	if record.Content == nil {
		record.Content = []byte{}
	}
	if profile.URL != "" {
		sealed, err := s.cipher.Seal([]byte(profile.URL), []byte("client-profile-url:"+profile.ID))
		if err != nil {
			return fmt.Errorf("seal client profile url: %w", err)
		}
		record.URLEncrypted = sealed
	}
	if profile.Usage != nil {
		encoded, err := json.Marshal(profile.Usage)
		if err != nil {
			return fmt.Errorf("encode client profile usage: %w", err)
		}
		record.UsageJSON = string(encoded)
	}
	return s.repository.PutClientProfile(ctx, record)
}

func viewOf(profile Profile) ProfileView {
	view := ProfileView{
		ID: profile.ID, Name: profile.Name, Type: string(profile.Type), URLMasked: MaskURL(profile.URL),
		UpdatedAt: profile.UpdatedAt, AutoUpdateMinutes: profile.AutoUpdateMinutes, Usage: profile.Usage,
		LastError: profile.LastError, SourceFormat: SourceFormatOf(profile.Content),
	}
	if profile.Type == ProfileRemote && profile.AutoUpdateMinutes > 0 {
		next := profile.UpdatedAt.Add(time.Duration(profile.AutoUpdateMinutes) * time.Minute)
		view.NextUpdateAt = &next
	}
	return view
}

// MaskURL keeps the scheme and host of a subscription URL: the path and
// query usually carry the token.
func MaskURL(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return "…"
	}
	return parsed.Scheme + "://" + parsed.Host + "/…"
}

func validateProfileURL(raw string) error {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%w: url must be an http or https address", ErrInvalid)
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
