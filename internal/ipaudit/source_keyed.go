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

// Opt-in fraud-intel sources: each runs only with the owner's key, caps its
// calls a day under the provider's free tier, and adds nothing to a report
// when the key is not set, so grades without them stay as they were

const (
	// ipqsDailyCap keeps under IPQS's free 1,000 lookups a month
	ipqsDailyCap = 30
	// ipdataDailyCap keeps under ipdata's free 1,500 requests a day
	ipdataDailyCap = 1400
)

// ipqsSource is IPQualityScore's Proxy & VPN Detection API
/*
IPQS 与 ipdata: 机主自带密钥才跑, 每日封顶, 不设密钥时报告不变
.agents/notes/implemented/feature/2027-01-02-ipaudit-keyed-sources.md
*/
func ipqsSource() Source {
	return Source{Name: "ipqualityscore", Phase: 1, Interval: 2 * time.Second, DailyCap: ipqsDailyCap, Collect: collectIPQS}
}

// ipqsClass maps IPQS connection_type; "Premium required." and unknown
// words give no vote
func ipqsClass(connection string) NetClass {
	switch strings.ToLower(strings.TrimSpace(connection)) {
	case "residential":
		return NetResidential
	case "mobile":
		return NetMobile
	case "corporate":
		return NetBusiness
	case "education":
		return NetEducation
	case "data center":
		return NetHosting
	}
	return ""
}

// collectIPQS reads the IPQS Proxy & VPN Detection API. The key travels in
// the IPQS-KEY header, never the URL. IPQS answers errors with 200 and
// success false
func collectIPQS(ctx context.Context, env Env, out *Notes) error {
	if env.Keys.IPQualityScore == "" {
		return ErrNoKey
	}
	if env.IP == "" {
		return fmt.Errorf("no exit ip")
	}
	var answer struct {
		Success         bool   `json:"success"`
		Message         string `json:"message"`
		FraudScore      int    `json:"fraud_score"`
		CountryCode     string `json:"country_code"`
		ConnectionType  string `json:"connection_type"`
		Proxy           bool   `json:"proxy"`
		VPN             bool   `json:"vpn"`
		Tor             bool   `json:"tor"`
		ActiveVPN       bool   `json:"active_vpn"`
		ActiveTor       bool   `json:"active_tor"`
		RecentAbuse     bool   `json:"recent_abuse"`
		FrequentAbuser  bool   `json:"frequent_abuser"`
		HighRiskAttacks bool   `json:"high_risk_attacks"`
		BotStatus       bool   `json:"bot_status"`
		AbuseVelocity   string `json:"abuse_velocity"`
	}
	header := http.Header{"Ipqs-Key": {env.Keys.IPQualityScore}}
	address := "https://www.ipqualityscore.com/api/json/ip?strictness=1&allow_public_access_points=true&ip=" + env.IP
	if err := getJSON(ctx, env, address, header, &answer); err != nil {
		return err
	}
	if !answer.Success {
		message := strings.ToLower(answer.Message)
		if strings.Contains(message, "credits") || strings.Contains(message, "exceeded") || strings.Contains(message, "quota") {
			return ErrQuotaExhausted
		}
		return fmt.Errorf("%s", firstNonEmpty(answer.Message, "unsuccessful answer"))
	}
	out.At("https://www.ipqualityscore.com/free-ip-lookup-proxy-vpn-test/lookup/" + env.IP)
	out.Country(answer.CountryCode)
	out.Class(CheckIPUsage, ipqsClass(answer.ConnectionType), "connection_type "+answer.ConnectionType)
	flagPrivacy(out, answer.VPN || answer.ActiveVPN, answer.Proxy, answer.Tor || answer.ActiveTor, false)
	score := strconv.Itoa(answer.FraudScore)
	summary := fmt.Sprintf("IPQS 欺诈分 %d", answer.FraudScore)
	switch {
	case answer.FraudScore >= 90:
		out.Bad(AxisReputation, KindThreat, CheckRisk, score, 25, summary+" (>= 90, 极可能欺诈)")
	case answer.FraudScore >= 85:
		out.Bad(AxisReputation, KindThreat, CheckRisk, score, 15, summary+" (>= 85, 高风险)")
	case answer.FraudScore >= 75:
		out.Bad(AxisReputation, KindThreat, CheckRisk, score, 10, summary+" (>= 75, 可疑)")
	default:
		out.Good(AxisReputation, KindThreat, CheckRisk, score, summary)
	}
	switch {
	case answer.HighRiskAttacks || answer.FrequentAbuser:
		out.Bad(AxisReputation, KindReports, CheckReports, "frequent", 20, "IPQS 记录频繁滥用或高危攻击")
	case answer.RecentAbuse:
		out.Bad(AxisReputation, KindReports, CheckReports, "recent", 10, "IPQS 记录近期滥用 (速度 "+firstNonEmpty(answer.AbuseVelocity, "未知")+")")
	default:
		out.Good(AxisReputation, KindReports, CheckReports, "none", "IPQS 没有近期滥用记录")
	}
	if answer.BotStatus {
		out.Info(AxisReputation, "bot", "true", "IPQS 观察到机器人流量 (不计分)")
	}
	return nil
}

func ipdataSource() Source {
	return Source{Name: "ipdata", Phase: 1, Interval: 2 * time.Second, DailyCap: ipdataDailyCap, Collect: collectIPData}
}

// collectIPData reads ipdata.co's threat and ASN fields; ipdata takes the
// key only as the api-key query, which the fetcher strips from errors
func collectIPData(ctx context.Context, env Env, out *Notes) error {
	if env.Keys.IPData == "" {
		return ErrNoKey
	}
	if env.IP == "" {
		return fmt.Errorf("no exit ip")
	}
	var answer struct {
		Message     string `json:"message"`
		CountryCode string `json:"country_code"`
		ASN         struct {
			ASN  string `json:"asn"`
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"asn"`
		Threat struct {
			IsTor           bool `json:"is_tor"`
			IsVPN           bool `json:"is_vpn"`
			IsICloudRelay   bool `json:"is_icloud_relay"`
			IsProxy         bool `json:"is_proxy"`
			IsDatacenter    bool `json:"is_datacenter"`
			IsAnonymous     bool `json:"is_anonymous"`
			IsKnownAttacker bool `json:"is_known_attacker"`
			IsKnownAbuser   bool `json:"is_known_abuser"`
			Blocklists      []struct {
				Name string `json:"name"`
			} `json:"blocklists"`
			Scores *struct {
				TrustScore  *int `json:"trust_score"`
				ThreatScore *int `json:"threat_score"`
			} `json:"scores"`
		} `json:"threat"`
	}
	address := withKey("https://api.ipdata.co/"+env.IP+"?fields=ip,country_code,asn,threat", "api-key", env.Keys.IPData)
	reply, err := env.Fetch.Get(ctx, Request{URL: address})
	if err != nil {
		return err
	}
	switch reply.Status {
	case http.StatusOK:
	case http.StatusTooManyRequests:
		return ErrRateLimited
	case http.StatusForbidden:
		// ipdata answers a spent free quota with 403
		_ = json.Unmarshal(reply.Body, &answer)
		if strings.Contains(strings.ToLower(answer.Message), "quota") {
			return ErrQuotaExhausted
		}
		return fmt.Errorf("answered 403")
	default:
		return fmt.Errorf("answered %d", reply.Status)
	}
	if err := json.Unmarshal(reply.Body, &answer); err != nil {
		return fmt.Errorf("decode: %w", err)
	}
	threat := answer.Threat
	out.At("https://ipdata.co/research")
	out.Country(answer.CountryCode)
	out.Class(CheckASNUsage, classOf(answer.ASN.Type), "asn.type "+answer.ASN.Type)
	if threat.IsDatacenter {
		out.Class(CheckIPUsage, NetHosting, "threat.is_datacenter")
	}
	flagPrivacy(out, threat.IsVPN, threat.IsProxy || (threat.IsAnonymous && !threat.IsICloudRelay), threat.IsTor, threat.IsICloudRelay)
	switch {
	case threat.IsKnownAttacker:
		out.Bad(AxisReputation, KindThreat, CheckRisk, "attacker", 30, "ipdata 认定为已知攻击来源 (攻击, 恶意软件, 僵尸网络)")
	case threat.IsKnownAbuser:
		out.Bad(AxisReputation, KindReports, CheckReports, "abuser", 15, "ipdata 认定为已知滥用来源 (垃圾邮件, 注册机器人)")
	default:
		out.Good(AxisReputation, KindThreat, CheckRisk, "none", "ipdata 没有攻击或滥用记录")
	}
	if len(threat.Blocklists) > 0 {
		names := make([]string, 0, len(threat.Blocklists))
		for _, list := range threat.Blocklists {
			names = append(names, list.Name)
		}
		out.Info(AxisReputation, CheckBlocklist, strconv.Itoa(len(names)), "ipdata 汇总的黑名单: "+strings.Join(names, ", ")+" (不另计分)")
	}
	if scores := threat.Scores; scores != nil && scores.TrustScore != nil {
		out.Info(AxisReputation, "trust", strconv.Itoa(*scores.TrustScore), fmt.Sprintf("ipdata 信任分 %d (不计分)", *scores.TrustScore))
	}
	return nil
}
