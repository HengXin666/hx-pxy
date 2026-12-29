package ipaudit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Reputation sources: what is on record against the exit itself. A source
// that cannot answer is skipped, never read as clean.

func proxycheckSource() Source {
	return Source{Name: "proxycheck", Phase: 1, Interval: 2 * time.Second, Collect: collectProxycheck}
}

func collectProxycheck(ctx context.Context, env Env, out *Notes) error {
	if env.IP == "" {
		return fmt.Errorf("no exit ip")
	}
	address := withKey("https://proxycheck.io/v2/"+env.IP+"?vpn=1&asn=1&risk=1", "key", env.Keys.ProxyCheck)
	var answer map[string]json.RawMessage
	if err := getJSON(ctx, env, address, nil, &answer); err != nil {
		return err
	}
	var status, message string
	_ = json.Unmarshal(answer["status"], &status)
	_ = json.Unmarshal(answer["message"], &message)
	if status == "denied" || status == "error" {
		if strings.Contains(strings.ToLower(message), "limit") {
			return ErrRateLimited
		}
		return fmt.Errorf("%s", firstNonEmpty(message, status))
	}
	var entry struct {
		ISOCode string `json:"isocode"`
		Proxy   string `json:"proxy"`
		Type    string `json:"type"`
		Risk    *int   `json:"risk"`
		Devices *struct {
			Address int `json:"address"`
			Subnet  int `json:"subnet"`
		} `json:"devices"`
	}
	if err := json.Unmarshal(answer[env.IP], &entry); err != nil {
		return fmt.Errorf("no entry for the exit")
	}
	out.At("https://proxycheck.io/v2/" + env.IP + "?vpn=1&asn=1")
	out.Country(entry.ISOCode)
	out.Class(CheckIPUsage, classOf(entry.Type), "type "+entry.Type)
	switch {
	case entry.Proxy == "yes":
		out.Bad(AxisReputation, KindProxyIntel, CheckPrivacy, "proxy", 15, "proxycheck 认定为代理 / VPN ("+entry.Type+")")
	case entry.Risk != nil && *entry.Risk >= 67:
		out.Bad(AxisReputation, KindProxyIntel, CheckRisk, strconv.Itoa(*entry.Risk), 15, fmt.Sprintf("proxycheck 风险 %d (危险档)", *entry.Risk))
	default:
		out.Good(AxisReputation, KindProxyIntel, CheckPrivacy, "none", "proxycheck 未认定为代理")
	}
	if entry.Risk != nil {
		out.Info(AxisReputation, CheckRisk, strconv.Itoa(*entry.Risk), fmt.Sprintf("proxycheck 风险分 %d", *entry.Risk))
	}
	if entry.Devices != nil {
		out.Info(AxisReputation, "shared.devices", strconv.Itoa(entry.Devices.Address),
			fmt.Sprintf("估计设备数: 本地址 %d, 本网段 %d (估计, 不计分)", entry.Devices.Address, entry.Devices.Subnet))
	}
	return nil
}

func layer3Source() Source {
	return Source{Name: "layer3", Phase: 1, Interval: 2 * time.Second, Collect: collectLayer3}
}

func collectLayer3(ctx context.Context, env Env, out *Notes) error {
	if env.IP == "" {
		return fmt.Errorf("no exit ip")
	}
	var answer struct {
		Type  string `json:"type"`
		Flags struct {
			Anonymizer bool `json:"anonymizer"`
			Proxy      bool `json:"proxy"`
			VPN        bool `json:"vpn"`
			Tor        bool `json:"tor"`
			Relay      bool `json:"relay"`
		} `json:"flags"`
		Location struct {
			Country string `json:"country"`
		} `json:"location"`
		Network struct {
			Type   string `json:"type"`
			Prefix string `json:"prefix"`
		} `json:"network"`
		ProxyMap *struct {
			Exits24 int `json:"exits_24"`
		} `json:"proxy_map"`
	}
	address := "https://api.layer3intel.com/open/" + env.IP
	if err := getJSON(ctx, env, address, nil, &answer); err != nil {
		return err
	}
	out.At(address)
	out.Country(answer.Location.Country)
	out.Class(CheckIPUsage, classOf(answer.Type), "type "+answer.Type)
	out.Class(CheckASNUsage, classOf(answer.Network.Type), "network.type "+answer.Network.Type)
	flags := answer.Flags
	flagPrivacy(out, flags.VPN, flags.Proxy || flags.Anonymizer, flags.Tor, flags.Relay)
	if answer.ProxyMap != nil {
		out.Info(AxisReputation, CheckNeighbours, strconv.Itoa(answer.ProxyMap.Exits24),
			fmt.Sprintf("同 /24 住宅代理出口 %d 个 (同段背景, 不归给本 IP)", answer.ProxyMap.Exits24))
	}
	return nil
}

func greynoiseSource() Source {
	return Source{Name: "greynoise", Phase: 1, Interval: 3 * time.Second, Collect: collectGreyNoise}
}

func collectGreyNoise(ctx context.Context, env Env, out *Notes) error {
	if env.IP == "" {
		return fmt.Errorf("no exit ip")
	}
	answer, err := env.Fetch.Get(ctx, Request{URL: "https://api.greynoise.io/v3/community/" + env.IP})
	if err != nil {
		return err
	}
	var body struct {
		Noise          bool   `json:"noise"`
		RIOT           bool   `json:"riot"`
		Classification string `json:"classification"`
		Message        string `json:"message"`
	}
	_ = json.Unmarshal(answer.Body, &body)
	out.At("https://viz.greynoise.io/ip/" + env.IP)
	switch {
	case answer.Status == http.StatusTooManyRequests:
		return ErrRateLimited
	case answer.Status == http.StatusNotFound && strings.Contains(body.Message, "not observed"):
		out.Good(AxisReputation, KindThreat, CheckScanning, "not-observed", "GreyNoise 未观测到它扫描互联网")
	case answer.Status != http.StatusOK:
		return fmt.Errorf("answered %d", answer.Status)
	case body.Classification == "malicious":
		out.Bad(AxisReputation, KindThreat, CheckScanning, "malicious", 30, "GreyNoise 观测到恶意扫描")
	case body.Noise:
		out.Bad(AxisReputation, KindThreat, CheckScanning, firstNonEmpty(body.Classification, "noise"), 10, "GreyNoise 观测到它在扫描互联网")
	default:
		out.Good(AxisReputation, KindThreat, CheckScanning, "quiet", "GreyNoise 记录里不是扫描源")
	}
	return nil
}

func shodanSource() Source {
	return Source{Name: "shodan-internetdb", Phase: 1, Interval: time.Second, Collect: collectShodan}
}

func collectShodan(ctx context.Context, env Env, out *Notes) error {
	if env.IP == "" {
		return fmt.Errorf("no exit ip")
	}
	address := "https://internetdb.shodan.io/" + env.IP
	answer, err := env.Fetch.Get(ctx, Request{URL: address})
	if err != nil {
		return err
	}
	out.At(address)
	if answer.Status == http.StatusNotFound {
		out.Info(AxisReputation, CheckOpenPorts, "", "Shodan 未收录开放端口 (未收录不等于家庭接入)")
		return nil
	}
	if answer.Status != http.StatusOK {
		return fmt.Errorf("answered %d", answer.Status)
	}
	var body struct {
		Ports []int    `json:"ports"`
		Tags  []string `json:"tags"`
	}
	if err := json.Unmarshal(answer.Body, &body); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	ports := make([]string, 0, len(body.Ports))
	for _, port := range body.Ports {
		ports = append(ports, strconv.Itoa(port))
	}
	note := "Shodan 看到开放端口 " + strings.Join(ports, ", ") + " (部署旁证, 不计分)"
	if len(body.Tags) > 0 {
		note += "; 标签 " + strings.Join(body.Tags, ", ")
	}
	out.Info(AxisReputation, CheckOpenPorts, strings.Join(ports, ","), note)
	return nil
}

func abuseIPDBSource() Source {
	return Source{Name: "abuseipdb", Phase: 1, Interval: 2 * time.Second, Collect: collectAbuseIPDB}
}

func collectAbuseIPDB(ctx context.Context, env Env, out *Notes) error {
	if env.Keys.AbuseIPDB == "" {
		return ErrNoKey
	}
	var answer struct {
		Data struct {
			Score        int    `json:"abuseConfidenceScore"`
			TotalReports int    `json:"totalReports"`
			LastReported string `json:"lastReportedAt"`
		} `json:"data"`
	}
	header := http.Header{"Key": {env.Keys.AbuseIPDB}, "Accept": {"application/json"}}
	address := "https://api.abuseipdb.com/api/v2/check?maxAgeInDays=90&ipAddress=" + env.IP
	if err := getJSON(ctx, env, address, header, &answer); err != nil {
		return err
	}
	data := answer.Data
	out.At("https://www.abuseipdb.com/check/" + env.IP)
	summary := fmt.Sprintf("AbuseIPDB 90 天举报 %d 次, 置信度 %d%%", data.TotalReports, data.Score)
	if data.LastReported != "" {
		summary += ", 最近 " + data.LastReported
	}
	switch {
	case data.Score >= 50:
		out.Bad(AxisReputation, KindReports, CheckReports, strconv.Itoa(data.Score), 30, summary)
	case data.Score >= 10:
		out.Bad(AxisReputation, KindReports, CheckReports, strconv.Itoa(data.Score), 10, summary)
	case data.TotalReports > 0:
		out.Info(AxisReputation, CheckReports, strconv.Itoa(data.Score), summary+" (低置信度, 不计分)")
	default:
		out.Good(AxisReputation, KindReports, CheckReports, "0", summary)
	}
	return nil
}

func scamalyticsSource() Source {
	return Source{Name: "scamalytics", Phase: 1, Interval: 2 * time.Second, Collect: collectScamalytics}
}

func collectScamalytics(ctx context.Context, env Env, out *Notes) error {
	if env.Keys.Scamalytics == "" || env.Keys.ScamalyticsUser == "" {
		return ErrNoKey
	}
	var answer struct {
		Scamalytics struct {
			Status string `json:"status"`
			Error  string `json:"error"`
			Score  int    `json:"scamalytics_score"`
			Risk   string `json:"scamalytics_risk"`
		} `json:"scamalytics"`
	}
	address := withKey("https://api11.scamalytics.com/v3/"+env.Keys.ScamalyticsUser+"/?ip="+env.IP, "key", env.Keys.Scamalytics)
	if err := getJSON(ctx, env, address, nil, &answer); err != nil {
		return err
	}
	result := answer.Scamalytics
	if result.Status != "ok" {
		return fmt.Errorf("%s", firstNonEmpty(result.Error, result.Status))
	}
	out.At("https://scamalytics.com/ip/" + env.IP)
	summary := fmt.Sprintf("Scamalytics 欺诈分 %d (%s; 可能是运营商级推断)", result.Score, result.Risk)
	switch strings.ToLower(result.Risk) {
	case "very high":
		out.Bad(AxisReputation, KindThreat, CheckRisk, strconv.Itoa(result.Score), 35, summary)
	case "high":
		out.Bad(AxisReputation, KindThreat, CheckRisk, strconv.Itoa(result.Score), 25, summary)
	case "medium":
		out.Bad(AxisReputation, KindThreat, CheckRisk, strconv.Itoa(result.Score), 10, summary)
	default:
		out.Good(AxisReputation, KindThreat, CheckRisk, strconv.Itoa(result.Score), summary)
	}
	return nil
}

func radarSource() Source {
	return Source{Name: "cloudflare-radar", Phase: 2, Interval: time.Second, Collect: collectRadar}
}

// collectRadar reads the ASN's human share and user estimate; ASN-level
// context only, it never moves the grade.
func collectRadar(ctx context.Context, env Env, out *Notes) error {
	if env.Keys.Cloudflare == "" {
		return ErrNoKey
	}
	if env.ASN == 0 {
		return fmt.Errorf("no asn from other sources")
	}
	header := http.Header{"Authorization": {"Bearer " + env.Keys.Cloudflare}}
	out.At(fmt.Sprintf("https://radar.cloudflare.com/traffic/as%d", env.ASN))
	var bots struct {
		Result struct {
			Summary map[string]string `json:"summary_0"`
		} `json:"result"`
	}
	address := fmt.Sprintf("https://api.cloudflare.com/client/v4/radar/http/summary/bot_class?asn=%d&dateRange=7d", env.ASN)
	if err := getJSON(ctx, env, address, header, &bots); err != nil {
		return err
	}
	if human := bots.Result.Summary["human"]; human != "" {
		out.Info(AxisASN, CheckHumanShare, human, fmt.Sprintf("AS%d 近 7 天人类流量占 %s%%", env.ASN, human))
	}
	var entity struct {
		Result struct {
			ASN struct {
				EstimatedUsers struct {
					EstimatedUsers *int `json:"estimatedUsers"`
				} `json:"estimatedUsers"`
			} `json:"asn"`
		} `json:"result"`
	}
	address = fmt.Sprintf("https://api.cloudflare.com/client/v4/radar/entities/asns/%d", env.ASN)
	if err := getJSON(ctx, env, address, header, &entity); err != nil {
		return err
	}
	if users := entity.Result.ASN.EstimatedUsers.EstimatedUsers; users != nil {
		out.Info(AxisASN, CheckUsers, strconv.Itoa(*users), fmt.Sprintf("AS%d 估计用户约 %d", env.ASN, *users))
	}
	return nil
}
