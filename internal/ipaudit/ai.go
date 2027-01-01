package ipaudit

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// AI reachability: each service is asked on its web front and its API host,
// as a server would ask, so the answer is the service's own region policy
// rather than what a browser's CORS rules let through. A service answers
// yes only when nothing said no

const cloudflareWall = "Just a moment..."

func aiSources() []Source {
	return []Source{
		{Name: "claude", Phase: 1, Interval: time.Second, Collect: collectClaude},
		{Name: "openai", Phase: 1, Interval: time.Second, Collect: collectOpenAI},
		{Name: "gemini", Phase: 1, Interval: time.Second, Collect: collectGemini},
	}
}

func aiCheck(service Service) Check       { return Check("ai." + string(service)) }
func aiRegionCheck(service Service) Check { return Check("ai." + string(service) + ".region") }

func (n *Notes) aiAnswer(service Service, page string, yes bool, note string) {
	n.At(page)
	value, signal := "no", SignalBad
	if yes {
		value, signal = "yes", SignalGood
	}
	n.add(Finding{Axis: AxisAI, Check: aiCheck(service), Value: value, Signal: signal, Note: note})
}

func (n *Notes) aiRegion(ctx context.Context, env Env, service Service, traceURL string) {
	if _, region, err := trace(ctx, env.Fetch, traceURL); err == nil && region != "" {
		n.At(traceURL)
		n.add(Finding{Axis: AxisAI, Check: aiRegionCheck(service), Value: region, Signal: SignalInfo,
			Note: fmt.Sprintf("%s 看到的地区 %s", service, region)})
	}
}

func collectClaude(ctx context.Context, env Env, out *Notes) error {
	web, webErr := env.Fetch.Get(ctx, Request{URL: "https://claude.ai/"})
	if webErr == nil {
		switch {
		case strings.Contains(web.Location, "unavailable-in-region"):
			out.aiAnswer(ServiceClaude, "https://claude.ai/", false, "claude.ai 跳到 地区不可用 页")
		case bytes.Contains(web.Body, []byte(cloudflareWall)):
		case web.Status == http.StatusForbidden:
			out.aiAnswer(ServiceClaude, "https://claude.ai/", false, "claude.ai 拒绝 (403)")
		case web.Status >= 200 && web.Status < 400:
			out.aiAnswer(ServiceClaude, "https://claude.ai/", true, "claude.ai 正常打开")
		}
	}
	const api = "https://api.anthropic.com/v1/messages"
	answer, apiErr := env.Fetch.Get(ctx, Request{URL: api})
	if apiErr == nil {
		switch {
		case answer.Status == http.StatusForbidden:
			out.aiAnswer(ServiceClaude, api, false, "Anthropic API 拒绝本地区 (403)")
		case answer.Status == http.StatusUnauthorized || answer.Status == http.StatusMethodNotAllowed || answer.Status == http.StatusNotFound:
			out.aiAnswer(ServiceClaude, api, true, fmt.Sprintf("Anthropic API 可达 (%d)", answer.Status))
		}
	}
	out.aiRegion(ctx, env, ServiceClaude, "https://claude.ai/cdn-cgi/trace")
	if webErr != nil && apiErr != nil {
		return webErr
	}
	return nil
}

func collectOpenAI(ctx context.Context, env Env, out *Notes) error {
	const api = "https://api.openai.com/v1/models"
	answer, apiErr := env.Fetch.Get(ctx, Request{URL: api})
	if apiErr == nil {
		switch {
		case bytes.Contains(answer.Body, []byte("unsupported_country")):
			out.aiAnswer(ServiceOpenAI, api, false, "OpenAI API: 不支持的国家或地区")
		case answer.Status == http.StatusUnauthorized:
			out.aiAnswer(ServiceOpenAI, api, true, "OpenAI API 可达 (401 要密钥)")
		}
	}
	const ios = "https://ios.chat.openai.com/"
	app, appErr := env.Fetch.Get(ctx, Request{URL: ios})
	if appErr == nil {
		switch {
		case app.Status == http.StatusForbidden || bytes.Contains(app.Body, []byte("Request is not allowed")):
			out.aiAnswer(ServiceOpenAI, ios, false, "ChatGPT iOS 入口拒绝 (常见于 VPN / 机房段)")
		case app.Status < 500:
			out.aiAnswer(ServiceOpenAI, ios, true, fmt.Sprintf("ChatGPT iOS 入口放行 (%d)", app.Status))
		}
	}
	out.aiRegion(ctx, env, ServiceOpenAI, "https://chatgpt.com/cdn-cgi/trace")
	if apiErr != nil && appErr != nil {
		return apiErr
	}
	return nil
}

var geminiRegion = regexp.MustCompile(`,2,1,200,"([A-Z]{3})"`)

// geminiUnsupported are the regions (as the Gemini page reports them) where
// Gemini and Gemini Code Assist refuse service; the page itself still opens
// there, so only the region tells. Google Code Assist answered "Detected
// location: CN" on the owner's machine (#235)
var geminiUnsupported = map[string]bool{
	"CHN": true, "HKG": true, "MAC": true, "PRK": true, "IRN": true, "CUB": true, "SYR": true, "RUS": true, "BLR": true,
}

var geminiRefusals = [][]byte{[]byte("not available in your country"), []byte("supported in your country")}

func collectGemini(ctx context.Context, env Env, out *Notes) error {
	const page = "https://gemini.google.com/"
	web, webErr := env.Fetch.Get(ctx, Request{URL: page})
	if webErr == nil {
		refused := false
		for _, refusal := range geminiRefusals {
			refused = refused || bytes.Contains(web.Body, refusal)
		}
		switch {
		case web.Status >= 300 && web.Status < 400 || refused:
			out.aiAnswer(ServiceGemini, page, false, "Gemini 网页显示本地区不可用")
		case web.Status == http.StatusOK:
			out.aiAnswer(ServiceGemini, page, true, "Gemini 网页正常打开")
		}
		if match := geminiRegion.FindSubmatch(web.Body); match != nil {
			region := string(match[1])
			out.At(page)
			out.add(Finding{Axis: AxisAI, Check: aiRegionCheck(ServiceGemini), Value: region, Signal: SignalInfo,
				Note: "Gemini 看到的地区 " + region})
			if geminiUnsupported[region] {
				out.aiAnswer(ServiceGemini, page, false, "Gemini 看到的地区 "+region+" 不在 Gemini 支持的地区里")
			}
		}
	}
	const api = "https://generativelanguage.googleapis.com/v1beta/models?key=hx-pxy-audit"
	answer, apiErr := env.Fetch.Get(ctx, Request{URL: api})
	if apiErr == nil && bytes.Contains(answer.Body, []byte("User location is not supported")) {
		out.aiAnswer(ServiceGemini, "https://generativelanguage.googleapis.com/", false, "Gemini API: 用户所在地区不支持")
	}
	if webErr != nil && apiErr != nil {
		return webErr
	}
	return nil
}

// judgeAI folds the AI findings: any no wins, then any yes, else unknown
func judgeAI(findings []Finding) map[Service]AIAccess {
	verdicts := map[Service]AIAccess{}
	for _, service := range AIServices {
		verdicts[service] = foldAccess(findings, aiCheck(service), aiRegionCheck(service))
	}
	return verdicts
}
