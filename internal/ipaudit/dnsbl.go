package ipaudit

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"
)

// Blocklists asked through DNS over HTTPS, from the node. Spamhaus refuses
// queries from public resolvers (127.255.255.x), so its answer is often a
// skip; a refusal is never read as "not listed".

const dohURL = "https://cloudflare-dns.com/dns-query"

type blocklist struct {
	zone    string
	label   string
	penalty int
	// policy is answers that mean a mail policy, not abuse (Spamhaus PBL)
	policy []string
	page   string
}

var blocklists = []blocklist{
	{zone: "zen.spamhaus.org", label: "Spamhaus ZEN", penalty: 20, policy: []string{"127.0.0.10", "127.0.0.11"},
		page: "https://check.spamhaus.org/listed/?searchterm=%s"},
	{zone: "bl.spamcop.net", label: "SpamCop", penalty: 15, page: "https://www.spamcop.net/w3m?action=checkblock&ip=%s"},
	{zone: "dnsbl.dronebl.org", label: "DroneBL", penalty: 20, page: "https://dronebl.org/lookup?ip=%s"},
}

func dnsblSource() Source {
	return Source{Name: "dnsbl", Phase: 1, Interval: time.Second, Collect: collectDNSBL}
}

func collectDNSBL(ctx context.Context, env Env, out *Notes) error {
	ip := net.ParseIP(env.IP).To4()
	if ip == nil {
		return fmt.Errorf("blocklists need an ipv4 exit")
	}
	reversed := fmt.Sprintf("%d.%d.%d.%d", ip[3], ip[2], ip[1], ip[0])
	answered := 0
	var lastErr error
	for _, list := range blocklists {
		listed, refused, err := queryBlocklist(ctx, env, reversed+"."+list.zone)
		if err != nil {
			lastErr = err
			continue
		}
		out.At(fmt.Sprintf(list.page, env.IP))
		switch {
		case refused:
			out.Info(AxisReputation, CheckBlocklist, list.zone, list.label+" 拒绝公共解析器查询, 结果未知")
			continue
		case len(listed) == 0:
			out.Good(AxisReputation, KindBlocklist, CheckBlocklist, list.zone, "不在 "+list.label)
		case onlyPolicy(listed, list.policy):
			out.Info(AxisReputation, CheckBlocklist, list.zone, list.label+" 列为邮件政策段 (PBL), 不是滥用")
		default:
			out.Bad(AxisReputation, KindBlocklist, CheckBlocklist, list.zone, list.penalty,
				fmt.Sprintf("在 %s 黑名单里 (%s)", list.label, strings.Join(listed, ", ")))
		}
		answered++
	}
	if answered == 0 && lastErr != nil {
		return lastErr
	}
	return nil
}

// queryBlocklist answers the A records of name; refused is the list's own
// "you may not query from here" code.
func queryBlocklist(ctx context.Context, env Env, name string) (listed []string, refused bool, err error) {
	answer, err := env.Fetch.Get(ctx, Request{URL: dohURL + "?type=A&name=" + name,
		Header: http.Header{"Accept": {"application/dns-json"}}})
	if err != nil {
		return nil, false, err
	}
	if answer.Status != http.StatusOK {
		return nil, false, fmt.Errorf("doh answered %d", answer.Status)
	}
	var body struct {
		Status int `json:"Status"`
		Answer []struct {
			Type int    `json:"type"`
			Data string `json:"data"`
		} `json:"Answer"`
	}
	if err := json.Unmarshal(answer.Body, &body); err != nil {
		return nil, false, fmt.Errorf("doh decode: %w", err)
	}
	switch body.Status {
	case 0, 3:
	default:
		return nil, false, fmt.Errorf("doh status %d", body.Status)
	}
	for _, record := range body.Answer {
		if record.Type != 1 {
			continue
		}
		if strings.HasPrefix(record.Data, "127.255.255.") {
			return nil, true, nil
		}
		listed = append(listed, record.Data)
	}
	return listed, false, nil
}

func onlyPolicy(listed, policy []string) bool {
	for _, code := range listed {
		found := false
		for _, allowed := range policy {
			found = found || code == allowed
		}
		if !found {
			return false
		}
	}
	return len(policy) > 0
}
