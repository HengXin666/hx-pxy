package clientprofile

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/subscription"
)

// FetchError is a profile download that failed; its message never carries
// the URL.
type FetchError struct{ Err error }

func (e *FetchError) Error() string { return "fetch_failed: " + e.Err.Error() }
func (e *FetchError) Unwrap() error { return e.Err }

// Fetched is a downloaded profile.
type Fetched struct {
	Content []byte
	Usage   *Usage
	// Title and UpdateHours are the server's suggestions (profile_hints.go);
	// empty and 0 when it sent none.
	Title       string
	UpdateHours int
}

// Fetcher downloads a remote profile.
type Fetcher interface {
	Fetch(ctx context.Context, url string) (Fetched, error)
}

// vergeUserAgent makes subscription servers answer with the Clash Meta
// document they give Clash Verge Rev, not a base64 node list.
const vergeUserAgent = "clash-verge/v2.4.0"

// SubscriptionFetcher reuses the subscription loader: its size limit,
// timeout, redirect cap and private-address guard (AGENTS.md §7) apply to
// client profiles too, instead of a second HTTP client with its own rules.
type SubscriptionFetcher struct {
	Loader subscription.SourceLoader
}

func (f SubscriptionFetcher) Fetch(ctx context.Context, url string) (Fetched, error) {
	result, err := f.Loader.Load(ctx, subscription.SourceRemote, subscription.SourceConfig{
		URL: url, UserAgent: vergeUserAgent, TimeoutSeconds: 30,
	}, subscription.FetchCondition{})
	if err != nil {
		return Fetched{}, err
	}
	return fetchedOf(result), nil
}

func (s *Service) fetch(ctx context.Context, url string) (Fetched, error) {
	if s.fetcher == nil {
		return Fetched{}, &FetchError{Err: errors.New("remote profiles are not available")}
	}
	fetched, err := s.fetcher.Fetch(ctx, url)
	if err != nil {
		fetched, err = s.fetchViaProxy(ctx, url, err)
	}
	if err != nil {
		return Fetched{}, &FetchError{Err: plainFetchError(err)}
	}
	if len(fetched.Content) == 0 {
		return Fetched{}, &FetchError{Err: plainFetchError(errors.New("profile download is empty"))}
	}
	return fetched, nil
}

// ParseUserInfo reads `upload=1; download=2; total=3; expire=1700000000`.
func ParseUserInfo(header string) *Usage {
	header = strings.TrimSpace(header)
	if header == "" {
		return nil
	}
	usage := &Usage{}
	found := false
	for _, part := range strings.Split(header, ";") {
		key, value, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		number, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil {
			continue
		}
		found = true
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "upload":
			usage.Upload = number
		case "download":
			usage.Download = number
		case "total":
			usage.Total = number
		case "expire":
			if number > 0 {
				expire := time.Unix(number, 0).UTC()
				usage.Expire = &expire
			}
		}
	}
	if !found {
		return nil
	}
	return usage
}
