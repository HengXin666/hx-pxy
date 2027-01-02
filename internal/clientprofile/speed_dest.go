package clientprofile

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Destinations of the multi-destination speed test (speed_multi.go, #253).
// Each one is a public download that honours a byte Range, so a test reads
// only what its budget allows. Netflix has no fixed address: its Open
// Connect URL is asked from fast.com through the node at test time, with
// the public token fast.com's own page carries; nothing is hard-coded.

// Destination kinds; videoBand looks only at SpeedKindVideo.
const (
	SpeedKindCDN    = "cdn"
	SpeedKindVideo  = "video"
	SpeedKindCustom = "custom"
)

const (
	fastPageLimit   = 256 << 10
	fastScriptLimit = 4 << 20
	fastAPILimit    = 64 << 10
)

// speedEndpoints are the addresses behind the built-in destinations.
type speedEndpoints struct {
	Cloudflare string // takes ?bytes=N
	Google     string
	Apple      string
	FastPage   string // fast.com home, whose app-*.js holds the token
	FastAPI    string
}

var defaultSpeedEndpoints = speedEndpoints{
	Cloudflare: "https://speed.cloudflare.com/__down",
	Google:     "https://dl.google.com/linux/direct/google-chrome-stable_current_amd64.deb",
	Apple:      "https://mensura.cdn-apple.com/api/v1/gm/large",
	FastPage:   "https://fast.com/",
	FastAPI:    "https://api.fast.com/netflix/speedtest/v2",
}

// speedDestination is one built-in or custom target; resolve returns the
// address to download for a budget of maxBytes.
type speedDestination struct {
	ID      string
	Label   string
	Kind    string
	resolve func(ctx context.Context, client *http.Client, maxBytes int64) (string, error)
}

// DefaultSpeedDestinations is the order used when a request names none.
var DefaultSpeedDestinations = []string{"cloudflare", "google", "netflix", "apple"}

func fixedURL(address string) func(context.Context, *http.Client, int64) (string, error) {
	return func(context.Context, *http.Client, int64) (string, error) { return address, nil }
}

func builtinSpeedDestinations(endpoints speedEndpoints) map[string]speedDestination {
	return map[string]speedDestination{
		"cloudflare": {ID: "cloudflare", Label: "Cloudflare", Kind: SpeedKindCDN,
			resolve: func(_ context.Context, _ *http.Client, maxBytes int64) (string, error) {
				return endpoints.Cloudflare + "?bytes=" + strconv.FormatInt(maxBytes, 10), nil
			}},
		// Google's edge, the network YouTube serves from; real googlevideo
		// segments need signed URLs, so this is an approximation.
		"google": {ID: "google", Label: "Google 边缘 (近似 YouTube)", Kind: SpeedKindVideo, resolve: fixedURL(endpoints.Google)},
		"netflix": {ID: "netflix", Label: "Netflix Open Connect", Kind: SpeedKindVideo,
			resolve: func(ctx context.Context, client *http.Client, _ int64) (string, error) {
				return resolveFastTarget(ctx, client, endpoints)
			}},
		"apple": {ID: "apple", Label: "Apple CDN", Kind: SpeedKindCDN, resolve: fixedURL(endpoints.Apple)},
	}
}

var (
	fastScriptPattern = regexp.MustCompile(`/app-[A-Za-z0-9]+\.js`)
	fastTokenPattern  = regexp.MustCompile(`token:"([A-Za-z0-9]+)"`)
)

// resolveFastTarget asks fast.com for the nearest Netflix Open Connect
// download, the way fast.com's page does: home page -> app script -> token
// -> API. Every read is size-capped.
func resolveFastTarget(ctx context.Context, client *http.Client, endpoints speedEndpoints) (string, error) {
	page, err := speedGet(ctx, client, endpoints.FastPage, fastPageLimit)
	if err != nil {
		return "", fmt.Errorf("fast.com page: %w", err)
	}
	script := fastScriptPattern.Find(page)
	if script == nil {
		return "", fmt.Errorf("fast.com page has no app script")
	}
	base, err := url.Parse(endpoints.FastPage)
	if err != nil {
		return "", err
	}
	code, err := speedGet(ctx, client, base.ResolveReference(&url.URL{Path: string(script)}).String(), fastScriptLimit)
	if err != nil {
		return "", fmt.Errorf("fast.com script: %w", err)
	}
	token := fastTokenPattern.FindSubmatch(code)
	if token == nil {
		return "", fmt.Errorf("fast.com script has no token")
	}
	query := url.Values{"https": {"true"}, "token": {string(token[1])}, "urlCount": {"1"}}
	body, err := speedGet(ctx, client, endpoints.FastAPI+"?"+query.Encode(), fastAPILimit)
	if err != nil {
		return "", fmt.Errorf("fast.com api: %w", err)
	}
	var answer struct {
		Targets []struct {
			URL string `json:"url"`
		} `json:"targets"`
	}
	if err := json.Unmarshal(body, &answer); err != nil || len(answer.Targets) == 0 {
		return "", fmt.Errorf("fast.com api gave no target")
	}
	target := answer.Targets[0].URL
	if err := checkSpeedURL(target); err != nil {
		return "", fmt.Errorf("fast.com target: %w", err)
	}
	return target, nil
}

func speedGet(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 hx-pxy")
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	return io.ReadAll(io.LimitReader(response.Body, limit))
}

func checkSpeedURL(address string) error {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return fmt.Errorf("%w: url must be http or https", ErrInvalid)
	}
	return nil
}

// publicSpeedURL drops the query, which for Open Connect carries a signed
// ticket, so results show where the bytes came from and nothing more.
func publicSpeedURL(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host + parsed.Path
}
