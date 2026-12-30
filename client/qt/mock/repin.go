package main

import (
	"fmt"
	"net/http"

	"github.com/HengXin666/hx-pxy/internal/listener"
)

// 改钉预览 (CLIENT_API §3.10.1), faked: the owner's shape, 37 enabled listeners pinned to nodes a subscription
// retired. Most have a live node of the same region; four are on JP nodes with no JP node left and three on bare
// IPs whose region cannot be read. Repinning or deleting removes rows; once none are left the checkup's pins link
// turns green (pinsRepinned).

func (s *server) repinPlan() []listener.Repin {
	if s.repinRows != nil || s.pinsRepinned {
		return s.repinRows
	}
	us := []string{"美国LisaMNZ-rl", "🇺🇸 United States 004", "美国极速07-rl", "🇺🇸 Santa Clara, CA", "🇺🇸 Los Angeles 12"}
	hk := []string{"🇭🇰 香港 01", "🇭🇰 香港 IEPL 03"}
	sg := []string{"🇸🇬 新加坡 02"}
	add := func(id, name, old, region, next, reason string) {
		s.repinRows = append(s.repinRows, listener.Repin{ListenerID: id, ListenerName: name, OldNodeID: "n-" + id, OldNodeName: old,
			OldState: "retired", Region: region, NewNodeID: map[bool]string{true: "n-new-" + id}[next != ""], NewNodeName: next, Reason: reason})
	}
	for i := 0; i < 22; i++ {
		add(fmt.Sprintf("l-us%02d", i), fmt.Sprintf("pq79%02d", 60+i), fmt.Sprintf("🇺🇸 美国 (United States) %d - xiaohe", 30+i/2), "US", us[i/2%len(us)], "")
	}
	for i := 0; i < 6; i++ {
		add(fmt.Sprintf("l-hk%02d", i), fmt.Sprintf("hk-resi-%02d", i+1), fmt.Sprintf("🇭🇰 香港 HKT %02d", 10+i), "HK", hk[i%len(hk)], "")
	}
	for i := 0; i < 2; i++ {
		add(fmt.Sprintf("l-sg%02d", i), fmt.Sprintf("sg-api-%02d", i+1), fmt.Sprintf("🇸🇬 新加坡 Akari %02d", 5+i), "SG", sg[0], "")
	}
	for i := 0; i < 4; i++ {
		add(fmt.Sprintf("l-jp%02d", i), fmt.Sprintf("harklane-%02d", i+1), fmt.Sprintf("🇯🇵 日本 (Japan) %d", 61+i), "JP", "", listener.RepinNoLiveNode)
	}
	for i, ip := range []string{"https 129.153.93.183", "https 38.28.193.39", "socks 45.76.12.9"} {
		add(fmt.Sprintf("l-ip%02d", i), fmt.Sprintf("probe-ip-%02d", i+1), ip, "", "", listener.RepinRegionUnknown)
	}
	return s.repinRows
}

// dropRepins removes the rows named by ids that pass keep, and reports them.
func (s *server) dropRepins(ids []any, keep func(listener.Repin) bool) []listener.Repin {
	want := map[string]bool{}
	for _, id := range ids {
		if str, ok := id.(string); ok {
			want[str] = true
		}
	}
	var dropped []listener.Repin
	rest := []listener.Repin{}
	for _, row := range s.repinPlan() {
		if want[row.ListenerID] && keep(row) {
			dropped = append(dropped, row)
			continue
		}
		rest = append(rest, row)
	}
	s.repinRows = rest
	if len(rest) == 0 {
		s.pinsRepinned = true
	}
	return dropped
}

func (s *server) repinRoutes(m *http.ServeMux) {
	p := prefix + "/listeners"
	m.HandleFunc("GET "+p+"/repin", s.read(func(*http.Request) any {
		return obj{"items": append([]listener.Repin{}, s.repinPlan()...)}
	}))
	m.HandleFunc("POST "+p+"/repin", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		ids, ok := b["ids"].([]any)
		if !ok {
			writeErr(w, 400, "invalid_request", "ids is required")
			return nil, false
		}
		moved := s.dropRepins(ids, func(row listener.Repin) bool { return row.NewNodeID != "" })
		return obj{"items": append([]listener.Repin{}, moved...)}, false
	}))
	m.HandleFunc("POST "+p+"/withheld/delete", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		ids, ok := b["ids"].([]any)
		if !ok || len(ids) == 0 {
			writeErr(w, 400, "invalid_request", "ids is required")
			return nil, false
		}
		for _, id := range ids {
			found := false
			for _, row := range s.repinPlan() {
				found = found || (row.ListenerID == id && row.NewNodeID == "")
			}
			if !found {
				writeErr(w, 422, "validation_failed", fmt.Sprintf("invalid listener: listener %v is not withheld without a replacement", id))
				return nil, false
			}
		}
		deleted := s.dropRepins(ids, func(row listener.Repin) bool { return row.NewNodeID == "" })
		return obj{"items": deleted}, false
	}))
}
