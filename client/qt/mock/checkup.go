package main

import (
	"net/http"
	"time"

	"github.com/HengXin666/hx-pxy/internal/checkup"
	"github.com/HengXin666/hx-pxy/internal/listener"
)

// The one-click checkup (CLIENT_API §3.10), faked: facts from the mock's state, the daemon's own verdict over them.
// One subscription fails with HTTP 403 until 修复 (refresh_sources) clears it, so the dialog shows a red link and a
// repair button. Once it is fixed the listeners pinned to retired nodes stay withheld, an amber link whose 修复
// (repin_listeners) moves them; a stale Mihomo of ours (PID 3131) is an amber link until then whose 打开修复环境 opens mock/envfix.go.

func (s *server) checkupRoutes(m *http.ServeMux) {
	m.HandleFunc("POST "+prefix+"/checkup", s.write(func(http.ResponseWriter, *http.Request, obj) (any, bool) {
		return s.fakeCheckup(), false
	}))
	m.HandleFunc("POST "+prefix+"/checkup/repair", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		action, _ := b["action"].(string)
		switch action {
		case checkup.ActionRefreshSources:
			s.checkupRepaired = true
		case checkup.ActionRuleMode:
			s.mode = "rule"
		case checkup.ActionRepinListeners:
			var all []any
			for _, row := range s.repinPlan() {
				all = append(all, row.ListenerID)
			}
			s.dropRepins(all, func(row listener.Repin) bool { return row.NewNodeID != "" })
		default:
			writeErr(w, 404, "unknown_action", "no repairer offers this action")
			return nil, false
		}
		return obj{"action": action, "ok": true, "report": s.fakeCheckup()}, false
	}))
}

func (s *server) fakeCheckup() checkup.Report {
	group := s.groups[0]
	n := s.resolve(group.Name)
	exitMs := n.Delay
	if !n.Alive {
		exitMs = 0
	}
	facts := checkup.Facts{
		Daemon:    checkup.DaemonFacts{Version: "0.3.19", Profile: "client"},
		Dataplane: checkup.DataplaneFacts{Available: true, Running: true, State: "running", PID: 4242, Version: "v1.19.29"},
		Client: checkup.Probe[checkup.ClientFacts]{Ran: true, Value: checkup.ClientFacts{
			MixedPort:   7897,
			Mode:        s.mode,
			SystemProxy: checkup.SystemProxyFact{Enabled: s.sysProxy, Applied: s.sysProxy, Desktop: "kde"},
			TUN:         checkup.TUNFact{Enabled: s.tun, Available: s.tunReason == "", Reason: s.tunReason, Active: s.tun && len(s.foreign) == 0 && s.tunReason == ""},
			ForeignTUN:  s.foreign,
			Profiles:    []checkup.SourceFact{{Kind: "profile", Name: "机场", Enabled: true, Active: true}},
		}},
		Subscriptions: checkup.Probe[[]checkup.SourceFact]{Ran: true},
		Processes:     checkup.Probe[[]checkup.Process]{Ran: true, Value: []checkup.Process{{PID: 4242, Comm: "mihomo"}, {PID: 900, Comm: "hxoad"}}},
		RouteDevice:   checkup.Probe[string]{Ran: true, Value: checkup.ManagedTUNDevice},
		DNS:           checkup.Probe[checkup.DNSFact]{Ran: true, Value: checkup.DNSFact{Host: "www.google.com", Addrs: []string{"198.18.0.42"}, FakeIP: true, Ms: 4}},
		Direct:        checkup.Probe[int]{Ran: true, Value: 38},
		ClockSkew:     checkup.Probe[time.Duration]{Ran: true, Value: 2 * time.Second},
		Now:           time.Now(),
		Exit: checkup.Probe[checkup.ExitFact]{Ran: true, Value: checkup.ExitFact{Host: "www.google.com", Rule: "MATCH",
			Chain: []string{group.Name}, Exit: n.Name, Ms: exitMs}},
	}
	if !s.checkupRepaired {
		facts.Subscriptions.Value = []checkup.SourceFact{{Kind: "server", Name: "主力机场", Enabled: true, FailureCode: "http_403", ConsecutiveFailures: 3}}
		facts.Processes.Value = append(facts.Processes.Value, checkup.Process{PID: 3131, Comm: "mihomo"})
	}
	if plan := s.repinPlan(); len(plan) > 0 {
		facts.Dataplane.Withheld = map[string]int{"pinned_node_unavailable": len(plan)}
		facts.Pins = checkup.Probe[[]checkup.PinFact]{Ran: true}
		for _, row := range plan {
			facts.Pins.Value = append(facts.Pins.Value, checkup.PinFact{Listener: row.ListenerName, Node: row.OldNodeName, Replacement: row.NewNodeName})
		}
	}
	report := checkup.Evaluate(facts)
	for index := range report.Checks {
		action := report.Checks[index].Action
		report.Checks[index].Repairable = action == checkup.ActionRefreshSources || action == checkup.ActionOpenEnvFix || action == checkup.ActionRuleMode ||
			action == checkup.ActionRepinListeners
	}
	report.At, report.DurationMs = time.Now().UTC(), 812
	return report
}
