package ipquality

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
)

// UnlockCheck asks one service whether it serves the node's exit.
type UnlockCheck struct {
	Service Service
	Check   func(ctx context.Context, fetch Fetcher) Unlock
}

// DefaultUnlockChecks maps every known service to its check.
var DefaultUnlockChecks = map[Service]UnlockCheck{
	ServiceClaude:  {ServiceClaude, checkClaude},
	ServiceOpenAI:  {ServiceOpenAI, checkOpenAI},
	ServiceGemini:  {ServiceGemini, checkGemini},
	ServiceYouTube: {ServiceYouTube, checkYouTube},
	ServiceNetflix: {ServiceNetflix, checkNetflix},
}

const (
	claudeURL        = "https://claude.ai/"
	claudeTraceURL   = "https://claude.ai/cdn-cgi/trace"
	openAIComplyURL  = "https://api.openai.com/compliance/cookie_requirements"
	openAIIOSURL     = "https://ios.chat.openai.com/"
	openAITraceURL   = "https://chatgpt.com/cdn-cgi/trace"
	geminiURL        = "https://gemini.google.com/"
	youtubePremium   = "https://www.youtube.com/premium"
	netflixOriginal  = "https://www.netflix.com/title/81280792"
	netflixLicensed  = "https://www.netflix.com/title/70143836"
	cloudflareWall   = "Just a moment..."
	openAIBlockedTxt = "unsupported_country"
	openAIRefused    = "Request is not allowed"
)

func failed(err error) Unlock { return Unlock{Status: UnlockUnknown, Error: err.Error()} }

// traceRegion is the country Cloudflare sees for a site; empty on failure.
func traceRegion(ctx context.Context, fetch Fetcher, url string) string {
	_, country, err := Trace(ctx, fetch, url)
	if err != nil {
		return ""
	}
	return country
}

// checkClaude: claude.ai sends unsupported regions to /app-unavailable-in-region.
func checkClaude(ctx context.Context, fetch Fetcher) Unlock {
	answer, err := fetch.Get(ctx, claudeURL)
	if err != nil {
		return failed(err)
	}
	region := traceRegion(ctx, fetch, claudeTraceURL)
	switch {
	case strings.Contains(answer.Location, "unavailable-in-region"):
		return Unlock{Status: UnlockNo, Region: region}
	case bytes.Contains(answer.Body, []byte(cloudflareWall)):
		return Unlock{Status: UnlockUnknown, Region: region, Error: "cloudflare challenge"}
	case answer.Status >= 200 && answer.Status < 400:
		return Unlock{Status: UnlockYes, Region: region}
	case answer.Status == 403:
		return Unlock{Status: UnlockNo, Region: region}
	}
	return Unlock{Status: UnlockUnknown, Region: region, Error: fmt.Sprintf("answered %d", answer.Status)}
}

// checkOpenAI: the API refuses unsupported countries, the iOS host refuses
// known VPN and datacenter ranges; both must pass.
func checkOpenAI(ctx context.Context, fetch Fetcher) Unlock {
	comply, err := fetch.Get(ctx, openAIComplyURL)
	if err != nil {
		return failed(err)
	}
	region := traceRegion(ctx, fetch, openAITraceURL)
	if bytes.Contains(comply.Body, []byte(openAIBlockedTxt)) {
		return Unlock{Status: UnlockNo, Region: region}
	}
	ios, err := fetch.Get(ctx, openAIIOSURL)
	if err != nil {
		return Unlock{Status: UnlockUnknown, Region: region, Error: err.Error()}
	}
	if ios.Status == 403 || bytes.Contains(ios.Body, []byte(openAIRefused)) {
		return Unlock{Status: UnlockNo, Region: region, Error: "vpn or datacenter range refused"}
	}
	return Unlock{Status: UnlockYes, Region: region}
}

var geminiRegion = regexp.MustCompile(`,2,1,200,"([A-Z]{3})"`)

var geminiRefusals = [][]byte{[]byte("not available in your country"), []byte("supported in your country")}

// checkGemini: unsupported regions are sent to the FAQ or shown a refusal;
// the app page names the region it serves as an ISO alpha-3 code.
func checkGemini(ctx context.Context, fetch Fetcher) Unlock {
	answer, err := fetch.Get(ctx, geminiURL)
	if err != nil {
		return failed(err)
	}
	if answer.Status >= 300 && answer.Status < 400 {
		return Unlock{Status: UnlockNo}
	}
	if answer.Status != 200 {
		return Unlock{Status: UnlockUnknown, Error: fmt.Sprintf("answered %d", answer.Status)}
	}
	region := ""
	if match := geminiRegion.FindSubmatch(answer.Body); match != nil {
		region = string(match[1])
	}
	for _, refusal := range geminiRefusals {
		if bytes.Contains(answer.Body, refusal) {
			return Unlock{Status: UnlockNo, Region: region}
		}
	}
	return Unlock{Status: UnlockYes, Region: region}
}

var youtubeRegion = regexp.MustCompile(`"(?:countryCode|GL)":"([A-Z]{2})"`)

// checkYouTube reads the region YouTube assigns; Premium missing means the
// region has no Premium, which usually marks a blocked or odd exit.
func checkYouTube(ctx context.Context, fetch Fetcher) Unlock {
	answer, err := fetch.Get(ctx, youtubePremium)
	if err != nil {
		return failed(err)
	}
	region := ""
	if match := youtubeRegion.FindSubmatch(answer.Body); match != nil {
		region = string(match[1])
	}
	switch {
	case answer.Status != 200:
		return Unlock{Status: UnlockUnknown, Region: region, Error: fmt.Sprintf("answered %d", answer.Status)}
	case bytes.Contains(answer.Body, []byte("Premium is not available in your country")):
		return Unlock{Status: UnlockNo, Region: region}
	}
	return Unlock{Status: UnlockYes, Region: region}
}

var netflixRegion = regexp.MustCompile(`netflix\.com/([a-z]{2})(?:-[a-z]{2})?/`)

// checkNetflix: a licensed title answering 200 is full access, an original
// alone is originals only.
func checkNetflix(ctx context.Context, fetch Fetcher) Unlock {
	licensed, err := fetch.Get(ctx, netflixLicensed)
	if err != nil {
		return failed(err)
	}
	region := "US"
	if match := netflixRegion.FindStringSubmatch(licensed.Location); match != nil {
		region = strings.ToUpper(match[1])
	}
	if licensed.Status == 200 || (licensed.Status >= 300 && licensed.Status < 400) {
		return Unlock{Status: UnlockYes, Region: region}
	}
	original, err := fetch.Get(ctx, netflixOriginal)
	if err != nil {
		return failed(err)
	}
	if original.Status == 200 || (original.Status >= 300 && original.Status < 400) {
		return Unlock{Status: UnlockPartial, Region: region}
	}
	return Unlock{Status: UnlockNo}
}
