package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// 失效节点清理 (SUBSCRIPTIONS.md, CLIENT_API §3.3.2): a seeded list of dead nodes covering every action, origin and
// source kind, plans (10 minutes, confirmable once), confirm with per-entry local / source results and tombstones with
// restore. A new plan puts back the nodes earlier demo confirms deleted, so every screenshot pass starts the same;
// the two seeded tombstones stay.

type cleanupState struct {
	mu      sync.Mutex
	dead    []obj
	tombs   []obj
	plans   map[string]time.Time // plan id -> expiry; removed once confirmed
	deleted map[string]obj       // node id -> dead entry, for restore
	seq     int
}

func newCleanupState() *cleanupState {
	now := time.Now().UTC()
	ago := func(d time.Duration) string { return now.Add(-d).Format(time.RFC3339) }
	src := func(kind string, deletable bool, detail string) obj {
		return obj{"kind": kind, "deletable": deletable, "ref": "", "detail": detail}
	}
	sub := []obj{{"subscription_id": "sub_1", "subscription_name": "良心云"}}
	item := func(id, name, proto, reason string, fails int, origin string, source obj, action string) obj {
		return obj{"node_id": id, "display_name": name, "protocol": proto, "lifecycle_state": "quarantined", "reason": reason,
			"consecutive_failures": fails, "first_seen_at": ago(30 * 24 * time.Hour), "sources": sub,
			"referenced_by": []string{}, "referenced_by_listeners": []string{}, "origin": origin, "source": source,
			"source_deletable": source["deletable"], "action": action, "last_checked_at": ago(20 * time.Minute)}
	}
	st := &cleanupState{plans: map[string]time.Time{}, deleted: map[string]obj{}}
	st.dead = []obj{
		item("nd_hk07", "🇭🇰香港07", "trojan", "probe_failed", 12, "subscription", src("subscription", false, "良心云"), "remove"),
		item("nd_jp03", "🇯🇵日本大阪03", "vmess", "retired", 0, "subscription", src("subscription", false, "良心云"), "remove"),
		item("nd_cf2", "CF-Tunnel-sfo2", "vless", "probe_failed", 31, "subscription", src("cf_worker", true, "hx-fleet-sfo2 (fleet 部署)"), "remove"),
		item("nd_ws1", "WsPxy-东京会话", "vless", "probe_failed", 8, "subscription", src("wspxy_session", true, "会话 ws-7f3a"), "remove"),
		item("nd_la3", "🇺🇸住宅 洛杉矶-3", "socks5", "probe_failed", 6, "residential", src("residential", false, "IPRoyal"), "remove"),
		item("nd_sg04", "🇸🇬新加坡04", "hysteria2", "probe_failed", 9, "subscription", src("subscription", false, "良心云"), "skip_referenced"),
		item("nd_kr02", "🇰🇷 서울 02", "vless", "probe_failed", 5, "subscription", src("subscription", false, "良心云"), "skip_recent_traffic"),
	}
	st.dead[5]["referenced_by"] = []string{"美国落地"}
	st.dead[6]["last_used_at"] = ago(2 * time.Hour)
	st.dead[1]["retired_at"] = ago(5 * 24 * time.Hour)
	st.tombs = []obj{
		{"node_id": "nd_old1", "fingerprint": "ffa0", "display_name": "🇹🇼台北01", "protocol": "trojan", "origin": "subscription",
			"reason": "retired", "plan_id": "cp-seed", "source_result": "not_requested", "deleted_at": ago(26 * time.Hour)},
		{"node_id": "nd_old2", "fingerprint": "ffa1", "display_name": "CF-Tunnel-lax1", "protocol": "vless", "origin": "subscription",
			"reason": "probe_failed", "plan_id": "cp-seed", "source_result": "deleted", "deleted_at": ago(26 * time.Hour)},
	}
	return st
}

func (st *cleanupState) report(withPlan bool) obj {
	removable := 0
	for _, d := range st.dead {
		if d["action"] == "remove" {
			removable++
		}
	}
	now := time.Now().UTC()
	out := obj{"dry_run": !withPlan, "generated_at": now.Format(time.RFC3339), "criteria": obj{"min_failures": 5, "dead_for": "72h0m0s"},
		"scanned": 312, "truncated": false, "removable": removable, "items": st.dead}
	if withPlan {
		st.seq++
		id := fmt.Sprintf("cp-%06d", st.seq)
		st.plans[id] = now.Add(10 * time.Minute)
		out["plan_id"], out["expires_at"] = id, now.Add(10*time.Minute).Format(time.RFC3339)
	}
	return out
}

func (s *server) cleanupRoutes(m *http.ServeMux) {
	st := s.cleanup
	locked := func(fn func(w http.ResponseWriter, r *http.Request)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			st.mu.Lock()
			defer st.mu.Unlock()
			fn(w, r)
		}
	}
	m.HandleFunc("GET "+serverPrefix+"/nodes/cleanup-plan", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, st.report(false)) }))
	m.HandleFunc("POST "+serverPrefix+"/nodes/cleanup-plan", locked(func(w http.ResponseWriter, _ *http.Request) {
		// the demo reset: nodes deleted by earlier confirms come back, their tombstones go
		for id, d := range st.deleted {
			st.dead = append(st.dead, d)
			delete(st.deleted, id)
		}
		kept := st.tombs[:0]
		for _, t := range st.tombs {
			if t["plan_id"] == "cp-seed" {
				kept = append(kept, t)
			}
		}
		st.tombs = kept
		order := map[string]int{"nd_hk07": 0, "nd_jp03": 1, "nd_cf2": 2, "nd_ws1": 3, "nd_la3": 4, "nd_sg04": 5, "nd_kr02": 6}
		sorted := make([]obj, len(st.dead))
		for _, d := range st.dead {
			sorted[order[d["node_id"].(string)]] = d
		}
		st.dead = sorted
		writeJSON(w, st.report(true))
	}))
	m.HandleFunc("POST "+serverPrefix+"/nodes/cleanup/{plan}/confirm", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Confirm      bool     `json:"confirm"`
			NodeIDs      []string `json:"node_ids"`
			SourceDelete []string `json:"source_delete"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeErr(w, 400, "invalid_request", "请求体不是 JSON")
			return
		}
		st.mu.Lock()
		defer st.mu.Unlock()
		if !body.Confirm {
			writeErr(w, 422, "confirmation_required", "confirm 必须为 true")
			return
		}
		exp, ok := st.plans[r.PathValue("plan")]
		if !ok {
			writeErr(w, 404, "cleanup_plan_not_found", "清理计划不存在")
			return
		}
		if time.Now().After(exp) {
			writeErr(w, 409, "cleanup_plan_expired", "清理计划已过期")
			return
		}
		delete(st.plans, r.PathValue("plan"))
		srcDel := map[string]bool{}
		for _, id := range body.SourceDelete {
			srcDel[id] = true
		}
		items := []obj{}
		deleted, skipped, sourceDeleted := 0, 0, 0
		keep := []obj{}
		want := map[string]bool{}
		for _, id := range body.NodeIDs {
			want[id] = true
		}
		now := time.Now().UTC().Format(time.RFC3339)
		for _, d := range st.dead {
			id := d["node_id"].(string)
			if !want[id] {
				keep = append(keep, d)
				continue
			}
			src := d["source"].(obj)
			res := obj{"node_id": id, "display_name": d["display_name"], "source_kind": src["kind"], "source_detail": src["detail"]}
			switch {
			case id == "nd_la3": // came back between plan and confirm
				res["local"], res["source"] = "skipped_recovered", "skipped"
				skipped++
				keep = append(keep, d)
			default:
				res["local"], res["source"] = "deleted", "not_requested"
				if srcDel[id] {
					if id == "nd_ws1" {
						res["source"], res["error"] = "failed", "控制 API 超时 (20s)"
					} else {
						res["source"] = "deleted"
						sourceDeleted++
					}
				}
				deleted++
				st.deleted[id] = d
				st.tombs = append([]obj{{"node_id": id, "fingerprint": "ff" + id, "display_name": d["display_name"], "protocol": d["protocol"],
					"origin": d["origin"], "reason": d["reason"], "plan_id": r.PathValue("plan"), "source_result": res["source"], "deleted_at": now}}, st.tombs...)
			}
			items = append(items, res)
		}
		st.dead = keep
		writeJSON(w, obj{"plan_id": r.PathValue("plan"), "applied_at": now, "deleted": deleted, "skipped": skipped,
			"source_deleted": sourceDeleted, "items": items})
	})
	m.HandleFunc("GET "+serverPrefix+"/nodes/tombstones", locked(func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, obj{"items": st.tombs}) }))
	m.HandleFunc("POST "+serverPrefix+"/nodes/tombstones/{id}/restore", locked(func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		for i, t := range st.tombs {
			if t["node_id"] != id {
				continue
			}
			st.tombs = append(st.tombs[:i], st.tombs[i+1:]...)
			if d, ok := st.deleted[id]; ok {
				st.dead = append(st.dead, d)
				delete(st.deleted, id)
			}
			writeJSON(w, obj{"node_id": id, "restored": true})
			return
		}
		writeErr(w, 404, "not_found", "没有这条删除记录")
	}))
}
