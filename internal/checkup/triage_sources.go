package checkup

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Exit sampling: when the exit does not answer, this many other members of
// its group are URL-tested at once, so "all nodes time out" is told apart
// from "this node is down".
const (
	sampleSize      = 8
	sampleTimeoutMs = 2500
	exitTimeoutMs   = 3500
)

// clockURLs answer plain HTTP with a Date header, so a skewed clock that
// breaks TLS still gets an answer. The first to answer wins.
var clockURLs = []string{"http://www.gstatic.com/generate_204", "http://www.baidu.com/"}

// remoteUnits are the user units of the remote tunnels the remote check knows.
var remoteUnits = []string{"hxoad.service", "cloudflared.service"}

// groupTypes are member types that are groups or built-ins, never sampled,
// lower case without dashes (select, url-test, URLTest all match).
var groupTypes = []string{"select", "selector", "urltest", "fallback", "loadbalance", "relay", "direct", "reject", "rejectdrop", "compatible", "pass", "dns"}

func isGroupType(kind string) bool {
	return slices.Contains(groupTypes, strings.ReplaceAll(strings.ToLower(kind), "-", ""))
}

// Nameservers reads the nameserver lines of the resolv.conf.
func (h SystemHost) Nameservers() ([]string, error) {
	path := h.ResolvConf
	if path == "" {
		path = "/etc/resolv.conf"
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return ParseNameservers(io.LimitReader(file, 64<<10)), nil
}

// ParseNameservers reads the nameserver lines of a resolv.conf.
func ParseNameservers(reader io.Reader) []string {
	var servers []string
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) >= 2 && fields[0] == "nameserver" {
			servers = append(servers, fields[1])
		}
	}
	return servers
}

// RemoteUnits lists the remote tunnel units enabled for this user's login.
func (h SystemHost) RemoteUnits() ([]string, error) {
	if h.ConfigHome == "" {
		return nil, nil
	}
	var enabled []string
	for _, unit := range remoteUnits {
		if _, err := os.Lstat(filepath.Join(h.ConfigHome, "systemd", "user", "default.target.wants", unit)); err == nil {
			enabled = append(enabled, unit)
		}
	}
	return enabled, nil
}

// ClockSkew asks web servers for their Date over plain HTTP, straight
// out (no proxy), and answers the local clock minus theirs.
func (h SystemHost) ClockSkew(ctx context.Context) (time.Duration, error) {
	client := &http.Client{Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	type answer struct {
		skew time.Duration
		err  error
	}
	answers := make(chan answer, len(clockURLs))
	for _, target := range clockURLs {
		go func() {
			skew, err := dateSkew(ctx, client, target)
			answers <- answer{skew, err}
		}()
	}
	var errs []error
	for range clockURLs {
		got := <-answers
		if got.err == nil {
			return got.skew, nil
		}
		errs = append(errs, got.err)
	}
	return 0, errors.Join(errs...)
}

func dateSkew(ctx context.Context, client *http.Client, target string) (time.Duration, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodHead, target, nil)
	if err != nil {
		return 0, err
	}
	sent := time.Now()
	response, err := client.Do(request)
	if err != nil {
		return 0, err
	}
	response.Body.Close()
	received := time.Now()
	date, err := http.ParseTime(response.Header.Get("Date"))
	if err != nil {
		return 0, errors.New("没有 Date 头")
	}
	// The server stamped its second somewhere in the round trip.
	local := sent.Add(received.Sub(sent) / 2)
	return local.Sub(date.Add(500 * time.Millisecond)), nil
}

// infoNodes lists the members of every group whose name carries the plan.
func infoNodes(ctx context.Context, client Client) ([]string, error) {
	groups, err := client.Groups(ctx)
	if err != nil {
		return nil, err
	}
	var found []string
	for _, group := range groups {
		for _, member := range group.All {
			if IsInfoNode(member.Name) && !slices.Contains(found, member.Name) {
				found = append(found, member.Name)
			}
		}
	}
	return found, nil
}

// sampleGroup URL-tests up to sampleSize members of the group that picked
// the dead exit, those that answered before first.
func sampleGroup(ctx context.Context, client Client, fact *ExitFact) {
	groups, err := client.Groups(ctx)
	if err != nil {
		return
	}
	index := slices.IndexFunc(groups, func(group clientprofile.Group) bool { return group.Name == fact.Group })
	if index < 0 {
		return
	}
	var alive, rest []string
	for _, member := range groups[index].All {
		if member.Name == fact.Exit || isGroupType(member.Type) || IsInfoNode(member.Name) {
			continue
		}
		if member.Alive && member.Delay > 0 {
			alive = append(alive, member.Name)
		} else {
			rest = append(rest, member.Name)
		}
	}
	names := append(alive, rest...)
	if len(names) > sampleSize {
		names = names[:sampleSize]
	}
	if len(names) == 0 {
		return
	}
	request := clientprofile.DelayBatchRequest{Names: names, URL: directTestURL, TimeoutMs: sampleTimeoutMs}
	tested := 0
	err = client.ProxyDelays(ctx, request, func(result clientprofile.DelayBatchResult) error {
		tested++
		if result.Delay > 0 {
			fact.Alive++
			if fact.Best == "" || result.Delay < fact.BestMs {
				fact.Best, fact.BestMs = result.Name, result.Delay
			}
		}
		return nil
	})
	if err == nil || tested == len(names) {
		fact.Sampled = tested
	}
}

// ExitGroup is the hop of the route that selects the exit.
func ExitGroup(chain []clientprofile.RouteHop, exit string) string {
	for index := len(chain) - 1; index >= 0; index-- {
		if chain[index].Now == exit {
			return chain[index].Name
		}
	}
	return ""
}

func usageOf(usage *clientprofile.Usage) *SourceUsage {
	if usage == nil {
		return nil
	}
	return &SourceUsage{Used: usage.Upload + usage.Download, Total: usage.Total, Expire: usage.Expire}
}

// configHome is $XDG_CONFIG_HOME, or ~/.config.
func configHome(home string) string {
	if dir := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(dir) {
		return dir
	}
	if home == "" {
		return ""
	}
	return filepath.Join(home, ".config")
}
