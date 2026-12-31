package main

import (
	"net/http"
	"testing"
)

func TestMockLeakCheckFollowsStrictMode(t *testing.T) {
	s := &server{token: "tkn", subs: map[chan [2]string]map[string]bool{}}
	mux := http.NewServeMux()
	s.leakRoutes(mux)
	h := s.auth(mux)
	none := ^uint64(0)
	count := func(out obj, severity string) int {
		n := 0
		for _, f := range out["findings"].([]any) {
			if f.(map[string]any)["severity"] == severity {
				n++
			}
		}
		return n
	}
	rec, out := call(t, h, "POST", prefix+"/leak-check", "", none)
	if rec.Code != 200 || out["leaking"] != true || out["tunOwner"] != "hx-pxy" || count(out, "leak") == 0 || count(out, "ok") == 0 {
		t.Fatalf("strict off: %d leaking=%v leaks=%d", rec.Code, out["leaking"], count(out, "leak"))
	}
	if len(out["path"].([]any)) != 6 || len(out["protocols"].([]any)) != 6 {
		t.Fatalf("path/protocols: %v", out["path"])
	}
	if rec, _ := call(t, h, "PUT", prefix+"/strict-mode", `{"enabled":true,"ipv6":"tunnel"}`, none); rec.Code != 400 {
		t.Fatalf("bad ipv6: %d", rec.Code)
	}
	rec, status := call(t, h, "PUT", prefix+"/strict-mode", `{"enabled":true}`, none)
	if rec.Code != 200 || status["strictMode"].(map[string]any)["enabled"] != true || status["strictMode"].(map[string]any)["ipv6"] != "block" {
		t.Fatalf("strict on: %d %v", rec.Code, status["strictMode"])
	}
	_, out = call(t, h, "POST", prefix+"/leak-check", "", none)
	if out["leaking"] != false || out["strictActive"] != true || count(out, "warn") != 1 {
		t.Fatalf("strict on: leaking=%v warns=%d", out["leaking"], count(out, "warn"))
	}
	s.foreign = []string{"Clash Verge"}
	_, out = call(t, h, "POST", prefix+"/leak-check", "", none)
	if out["tunOwner"] != "foreign" || out["strictActive"] != false || out["leaking"] != true {
		t.Fatalf("foreign TUN: owner=%v strict=%v", out["tunOwner"], out["strictActive"])
	}
}
