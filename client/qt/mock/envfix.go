package main

import (
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/HengXin666/hx-pxy/internal/envrepair"
)

// Environment repair (CLIENT_API §3.9), faked: a preview with one row of each privilege a person meets (a dead desktop
// proxy and a leftover ip rule hx-pxy runs itself, a root resolv.conf with its command, Clash Verge's port reported
// only). 修复所选 marks the runnable ticked ids done and records one backup; 撤销 brings the rows back. Nothing on the
// machine is touched. The checkup's stale Mihomo (mock/checkup.go) points here through open_envfix.

func (s *server) envfixRoutes(m *http.ServeMux) {
	plan := []envrepair.Action{
		{ID: "system_proxy:kde:7890", Kind: envrepair.KindSystemProxy, Privilege: envrepair.PrivilegeUser, Target: "KDE 系统代理",
			Summary: "系统代理指向 127.0.0.1:7890, 那里没有程序在听; 改回不用代理", Undoable: true},
		{ID: "ip_rule:inet:9100:ab", Kind: envrepair.KindIPRule, Privilege: envrepair.PrivilegeNetAdmin, Target: "ip rule 9100",
			Summary: "优先级 9100 的路由规则指向空表 2022, 上次 TUN 留下的", Undoable: true},
		{ID: "stale_mihomo:3131", Kind: envrepair.KindStaleMihomo, Privilege: envrepair.PrivilegeUser, Target: "mihomo (PID 3131)",
			Summary: "hx-pxy 之前启动的 Mihomo 还在跑, 守护进程已不管它"},
		{ID: "resolv_conf", Kind: envrepair.KindResolvConf, Privilege: envrepair.PrivilegeRoot, Target: "/etc/resolv.conf",
			Summary: "DNS 指向 198.18.0.2 (旧 TUN 的 fake-ip), 需要 root 改回", Manual: "sudo systemctl restart systemd-resolved"},
		{ID: "foreign_port:7897:verge", Kind: envrepair.KindForeignPort, Privilege: envrepair.PrivilegeReport, Target: "端口 7897",
			Summary: "Clash Verge (verge-mihomo) 占着 7897; 只报告, 不动"},
	}
	done := map[string]bool{}
	var backups []envrepair.Backup
	p := prefix + "/envfix"
	m.HandleFunc("GET "+p, s.read(func(*http.Request) any {
		actions := []envrepair.Action{}
		for _, action := range plan {
			if !done[action.ID] {
				actions = append(actions, action)
			}
		}
		return envrepair.Plan{Actions: actions, CheckedAt: time.Now().UTC()}
	}))
	m.HandleFunc("POST "+p+"/apply", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		ids, _ := b["ids"].([]any)
		if len(ids) == 0 {
			writeErr(w, 400, "invalid_request", "ids must list 1 to 256 actions")
			return nil, false
		}
		result := envrepair.ApplyResult{Results: []envrepair.Result{}}
		backup := envrepair.Backup{ID: fmt.Sprintf("20261229-%03d", len(backups)+1), CreatedAt: time.Now().UTC()}
		for _, raw := range ids {
			id, _ := raw.(string)
			index := slices.IndexFunc(plan, func(a envrepair.Action) bool { return a.ID == id })
			switch {
			case index < 0 || done[id]:
				result.Results = append(result.Results, envrepair.Result{ID: id, Status: envrepair.StatusGone})
			case !plan[index].Executable():
				result.Results = append(result.Results, envrepair.Result{ID: id, Status: envrepair.StatusManual, Manual: plan[index].Manual})
			default:
				done[id] = true
				backup.Entries = append(backup.Entries, envrepair.Entry{Action: plan[index], Step: envrepair.Step{Op: envrepair.OpNone}})
				result.Results = append(result.Results, envrepair.Result{ID: id, Status: envrepair.StatusDone})
			}
		}
		if len(backup.Entries) > 0 {
			backups = append([]envrepair.Backup{backup}, backups...)
			result.BackupID = backup.ID
		}
		return result, false
	}))
	m.HandleFunc("GET "+p+"/backups", s.read(func(*http.Request) any {
		return obj{"backups": append([]envrepair.Backup{}, backups...)}
	}))
	m.HandleFunc("POST "+p+"/backups/{id}/undo", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		index := slices.IndexFunc(backups, func(b envrepair.Backup) bool { return b.ID == r.PathValue("id") })
		if index < 0 {
			writeErr(w, 404, "not_found", "没有这个备份")
			return nil, false
		}
		if backups[index].UndoneAt != nil {
			writeErr(w, 409, "undo_incomplete", "这个备份已经撤销过")
			return nil, false
		}
		now := time.Now().UTC()
		backups[index].UndoneAt = &now
		for _, entry := range backups[index].Entries {
			delete(done, entry.Action.ID)
		}
		return backups[index], false
	}))
}
