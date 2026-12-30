package ipaudit

import (
	"bytes"
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Streaming: whether the exit gets a service's licensed catalogue, read the
// way IP check scripts read it. Netflix answers a licensed (non-original)
// title page only where that title is offered; YouTube Premium says so on
// its landing page where it is not sold

// Stream is a streaming service checked through the node
type Stream string

const (
	StreamNetflix Stream = "netflix"
	StreamYouTube Stream = "youtube"
)

// StreamServices are checked on every audit
var StreamServices = []Stream{StreamNetflix, StreamYouTube}

// netflixLicensedTitle is a licensed title offered in most Netflix regions
// but not in originals-only ones
const netflixLicensedTitle = "https://www.netflix.com/title/81280792"

const youtubePremium = "https://www.youtube.com/premium"

var youtubeCountry = regexp.MustCompile(`"countryCode":"([A-Z]{2})"`)

func streamSources() []Source {
	return []Source{
		{Name: "netflix", Phase: 1, Interval: 2 * time.Second, Collect: collectNetflix},
		{Name: "youtube", Phase: 1, Interval: 2 * time.Second, Collect: collectYouTube},
	}
}

func streamCheck(stream Stream) Check       { return Check("stream." + string(stream)) }
func streamRegionCheck(stream Stream) Check { return Check("stream." + string(stream) + ".region") }

func (n *Notes) streamAnswer(stream Stream, yes bool, note string) {
	value, signal := "no", SignalBad
	if yes {
		value, signal = "yes", SignalGood
	}
	n.add(Finding{Axis: AxisStream, Check: streamCheck(stream), Value: value, Signal: signal, Note: note})
}

func (n *Notes) streamRegion(stream Stream, region string) {
	n.add(Finding{Axis: AxisStream, Check: streamRegionCheck(stream), Value: region, Signal: SignalInfo,
		Note: string(stream) + " 看到的地区 " + region})
}

var netflixRegion = regexp.MustCompile(`netflix\.com/([a-z]{2})(?:-[a-z]{2})?/title/`)

func collectNetflix(ctx context.Context, env Env, out *Notes) error {
	answer, err := env.Fetch.Get(ctx, Request{URL: netflixLicensedTitle})
	if err != nil {
		return err
	}
	out.At(netflixLicensedTitle)
	switch {
	case answer.Status == http.StatusOK:
		out.streamAnswer(StreamNetflix, true, "Netflix 非自制剧可看")
	case answer.Status >= 300 && answer.Status < 400 && strings.Contains(answer.Location, "/title/"):
		out.streamAnswer(StreamNetflix, true, "Netflix 非自制剧可看 (跳到本地区页)")
		if match := netflixRegion.FindStringSubmatch(answer.Location); match != nil {
			out.streamRegion(StreamNetflix, strings.ToUpper(match[1]))
		}
	case answer.Status == http.StatusNotFound:
		out.streamAnswer(StreamNetflix, false, "Netflix 只有自制剧 (非自制剧 404)")
	case answer.Status == http.StatusForbidden:
		out.streamAnswer(StreamNetflix, false, "Netflix 拒绝本出口 (403)")
	}
	return nil
}

func collectYouTube(ctx context.Context, env Env, out *Notes) error {
	answer, err := env.Fetch.Get(ctx, Request{URL: youtubePremium})
	if err != nil {
		return err
	}
	out.At(youtubePremium)
	switch {
	case bytes.Contains(answer.Body, []byte("Premium is not available in your country")):
		out.streamAnswer(StreamYouTube, false, "YouTube Premium 本地区不提供")
	case answer.Status == http.StatusOK:
		out.streamAnswer(StreamYouTube, true, "YouTube Premium 可开通")
	}
	if match := youtubeCountry.FindSubmatch(answer.Body); match != nil {
		out.streamRegion(StreamYouTube, string(match[1]))
	}
	return nil
}

// foldAccess reads one yes/no check: any no wins, then any yes, else unknown
func foldAccess(findings []Finding, check, region Check) AIAccess {
	access := AIAccess{Access: AccessUnknown}
	for _, finding := range findings {
		switch finding.Check {
		case check:
			if finding.Value == "no" {
				access.Access = AccessNo
			} else if access.Access == AccessUnknown {
				access.Access = AccessYes
			}
		case region:
			access.Region = finding.Value
		}
	}
	return access
}

func judgeStreaming(findings []Finding) map[Stream]AIAccess {
	verdicts := map[Stream]AIAccess{}
	for _, stream := range StreamServices {
		verdicts[stream] = foldAccess(findings, streamCheck(stream), streamRegionCheck(stream))
	}
	return verdicts
}
