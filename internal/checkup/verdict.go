package checkup

// The verdict is a pure function of Facts: an ordered table of checks, each
// with the checks it stands on. A check whose base failed is skipped with a
// pointer to that base, so the owner reads the first broken link, not ten
// red lights for one cause.

type chainLink struct {
	id    string
	title string
	needs []string
	eval  func(Facts) Check
}

// chain is the checkup order: the daemon outwards to the remote tunnel.
var chain = []chainLink{
	{CheckDaemon, "守护进程", nil, evalDaemon},
	{CheckMihomo, "数据面 Mihomo", []string{CheckDaemon}, evalMihomo},
	{CheckConfig, "配置", []string{CheckMihomo}, evalConfig},
	{CheckMode, "代理模式", []string{CheckMihomo}, evalMode},
	{CheckSubscriptions, "订阅", []string{CheckDaemon}, evalSubscriptions},
	{CheckConflicts, "冲突", []string{CheckDaemon}, evalConflicts},
	{CheckSystemProxy, "系统代理", []string{CheckMihomo}, evalSystemProxy},
	{CheckTUN, "TUN", []string{CheckMihomo}, evalTUN},
	{CheckDNS, "DNS", []string{CheckDaemon}, evalDNS},
	{CheckClock, "系统时间", nil, evalClock},
	{CheckDirect, "直连", []string{CheckMihomo}, evalDirect},
	{CheckProxy, "代理出口", []string{CheckConfig, CheckDirect}, evalProxy},
	{CheckRemote, "远程隧道", nil, evalRemote},
}

// Evaluate turns the facts into the ordered chain and its verdict.
func Evaluate(facts Facts) Report {
	report := Report{Verdict: "ok", Summary: "链路正常", Checks: make([]Check, 0, len(chain))}
	// root maps a failed check to itself and a check skipped for a failed
	// base to that base, so a skip carries down the chain.
	root := make(map[string]string, len(chain))
	titles := make(map[string]string, len(chain))
	var firstWarn *Check
	for _, link := range chain {
		titles[link.id] = link.title
		var check Check
		if blocked := blockedBy(link.needs, root); blocked != "" {
			check = Check{Status: StatusSkip, Detail: "先修好「" + titles[blocked] + "」"}
			root[link.id] = blocked
		} else if check = link.eval(facts); check.Status == StatusFail {
			root[link.id] = link.id
		}
		check.ID, check.Title = link.id, link.title
		report.Checks = append(report.Checks, check)
	}
	for index := range report.Checks {
		check := &report.Checks[index]
		switch {
		case check.Status == StatusFail && report.First == "":
			report.Verdict, report.First = "fail", check.ID
			report.Summary = check.Title + ": " + check.Cause
		case check.Status == StatusWarn && firstWarn == nil:
			firstWarn = check
		}
	}
	if report.First == "" && firstWarn != nil {
		report.Verdict, report.First = "warn", firstWarn.ID
		report.Summary = firstWarn.Title + ": " + firstWarn.Cause
	}
	return report
}

// blockedBy is the failed check behind the first base that failed.
func blockedBy(needs []string, root map[string]string) string {
	for _, need := range needs {
		if failed := root[need]; failed != "" {
			return failed
		}
	}
	return ""
}
