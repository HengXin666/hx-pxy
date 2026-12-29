package ipaudit

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// fixtureNet answers from a URL map; any other URL is a network error.
type fixtureNet map[string]Response

func (f fixtureNet) Get(_ context.Context, request Request) (Response, error) {
	answer, ok := f[request.URL]
	if !ok {
		return Response{}, fmt.Errorf("no fixture for %s", request.URL)
	}
	return answer, nil
}

func loadFixture(t *testing.T, dir string) fixtureNet {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", dir, "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var index map[string]struct {
		Status   int    `json:"status"`
		Location string `json:"location"`
		Body     string `json:"body"`
	}
	if err := json.Unmarshal(raw, &index); err != nil {
		t.Fatal(err)
	}
	net := fixtureNet{}
	for url, entry := range index {
		body, err := os.ReadFile(filepath.Join("testdata", dir, entry.Body))
		if err != nil {
			t.Fatal(err)
		}
		net[url] = Response{Status: entry.Status, Location: entry.Location, Body: body}
	}
	return net
}

func jsonAnswer(body string) Response { return Response{Status: 200, Body: []byte(body)} }

var testClock = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

func testAuditor() *Auditor {
	now := func() time.Time { return testClock }
	limiter := NewLimiter(now)
	limiter.sleep = func(context.Context, time.Duration) error { return nil }
	return &Auditor{Sources: DefaultSources(), Cache: NewCache(DefaultTTL, 16), Limits: limiter, Now: now, Parallel: 4}
}

// exitNet is a hand-written exit: the trace plus whatever the scenario adds.
func exitNet(ip string, extra map[string]Response) fixtureNet {
	net := fixtureNet{"https://1.1.1.1/cdn-cgi/trace": {Status: 200, Body: []byte("ip=" + ip + "\nloc=US\n")}}
	for url, answer := range extra {
		net[url] = answer
	}
	return net
}

const (
	notListed = `{"Status":3,"Answer":[]}`
	guestOK   = "<html>ok</html>"
)

// cleanGuest is every guest test passing and every keyless reputation
// source answering clean for ip.
func cleanGuest(ip string) map[string]Response {
	reversed := map[string]string{"203.0.113.10": "10.113.0.203", "192.0.2.20": "20.2.0.192"}[ip]
	return map[string]Response{
		"https://www.google.com/search?q=weather&hl=en":                                       {Status: 200, Body: []byte(guestOK)},
		"https://www.reddit.com/r/popular/":                                                   {Status: 200, Body: []byte(guestOK)},
		"https://www.instagram.com/instagram/":                                                {Status: 200, Body: []byte(guestOK)},
		"https://www.threads.com/@instagram":                                                  {Status: 200, Body: []byte(guestOK)},
		"https://api.greynoise.io/v3/community/" + ip:                                         {Status: 404, Body: []byte(`{"message":"IP not observed scanning the internet."}`)},
		"https://cloudflare-dns.com/dns-query?type=A&name=" + reversed + ".bl.spamcop.net":    jsonAnswer(notListed),
		"https://cloudflare-dns.com/dns-query?type=A&name=" + reversed + ".dnsbl.dronebl.org": jsonAnswer(notListed),
	}
}
