package ipaudit

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Guest tests: the pages a logged-out browser would open, read as plain
// HTTP through the node. How big sites treat an anonymous visitor is the
// strongest signal of how the exit is seen. No browser runs anywhere.

type guestTest struct {
	name    string
	label   string
	url     string
	penalty int
	judge   func(Response) (passed bool, known bool, note string)
}

var guestTests = []guestTest{
	{name: "google", label: "Google 搜索", url: "https://www.google.com/search?q=weather&hl=en", penalty: 25, judge: judgeGoogle},
	{name: "reddit", label: "Reddit 游客", url: "https://www.reddit.com/r/popular/", penalty: 15, judge: judgeReddit},
	{name: "instagram", label: "Instagram 主页", url: "https://www.instagram.com/instagram/", penalty: 10, judge: judgeLoginWall("/accounts/login")},
	{name: "threads", label: "Threads 主页", url: "https://www.threads.com/@instagram", penalty: 5, judge: judgeLoginWall("/login")},
}

func judgeGoogle(answer Response) (bool, bool, string) {
	switch {
	case strings.Contains(answer.Location, "/sorry/") || answer.Status == http.StatusTooManyRequests:
		return false, true, "弹出人机验证 (sorry 页)"
	case answer.Status == http.StatusOK && bytes.Contains(answer.Body, []byte("unusual traffic")):
		return false, true, "提示异常流量"
	case answer.Status == http.StatusOK:
		return true, true, "正常返回搜索页"
	}
	return false, false, fmt.Sprintf("answered %d", answer.Status)
}

func judgeReddit(answer Response) (bool, bool, string) {
	switch {
	case answer.Status == http.StatusForbidden && bytes.Contains(answer.Body, []byte("blocked by network security")):
		return false, true, "被网络安全策略拦截"
	case answer.Status >= 300 && answer.Status < 400 && strings.Contains(answer.Location, "login"):
		return false, true, "强制跳转登录"
	case answer.Status == http.StatusForbidden:
		return false, true, "403 拒绝游客"
	case answer.Status == http.StatusOK:
		return true, true, "游客可正常浏览"
	}
	return false, false, fmt.Sprintf("answered %d", answer.Status)
}

func judgeLoginWall(loginPath string) func(Response) (bool, bool, string) {
	return func(answer Response) (bool, bool, string) {
		switch {
		case answer.Status >= 300 && answer.Status < 400 && strings.Contains(answer.Location, loginPath):
			return false, true, "强制跳转登录页"
		case answer.Status == http.StatusOK:
			return true, true, "公开主页可游客打开"
		}
		return false, false, fmt.Sprintf("answered %d", answer.Status)
	}
}

func guestSources() []Source {
	sources := make([]Source, 0, len(guestTests))
	for _, test := range guestTests {
		sources = append(sources, Source{Name: test.name, Phase: 1, Interval: 2 * time.Second, Collect: test.collect})
	}
	return sources
}

func (t guestTest) collect(ctx context.Context, env Env, out *Notes) error {
	answer, err := env.Fetch.Get(ctx, Request{URL: t.url})
	if err != nil {
		return err
	}
	passed, known, note := t.judge(answer)
	if !known {
		return fmt.Errorf("%s", note)
	}
	out.At(t.url)
	if passed {
		out.Good(AxisLive, "", CheckGuest, "pass", t.label+": "+note)
		return nil
	}
	out.Bad(AxisLive, "", CheckGuest, "blocked", t.penalty, t.label+": "+note)
	return nil
}
