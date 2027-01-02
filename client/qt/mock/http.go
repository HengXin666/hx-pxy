package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// ---- http ----

func (s *server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mock/geoip" { // stands in for api.ip.sb/geoip (HX_PXY_EXIT_IP_URL), no token
			s.geoip(w)
			return
		}
		// hx-pxyd answers system/info to a local caller without the token (internal/api/auth.go)
		if r.Header.Get("Authorization") != "Bearer "+s.token && r.URL.Path != serverPrefix+"/system/info" {
			writeErr(w, 401, "unauthorized", "缺少或错误的本机令牌")
			return
		}
		s.mu.Lock()
		w.Header().Set("X-HX-Revision", strconv.FormatUint(s.revision, 10))
		s.mu.Unlock()
		next.ServeHTTP(w, r)
	})
}

func writeErr(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(obj{"error": obj{"code": code, "message": msg}})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// write locks the state, checks If-Match, runs fn; fn returns the response body or an error triple.
func (s *server) write(fn func(w http.ResponseWriter, r *http.Request, body obj) (any, bool)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		body := obj{}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") && len(raw) > 0 {
			if json.Unmarshal(raw, &body) != nil {
				writeErr(w, 400, "bad_request", "请求体不是 JSON")
				return
			}
		}
		body["_raw"] = string(raw)
		s.mu.Lock()
		defer s.mu.Unlock()
		if im := r.Header.Get("If-Match"); im != "" && im != strconv.FormatUint(s.revision, 10) {
			writeErr(w, 409, "revision_conflict", "状态已被另一个前端修改")
			return
		}
		out, changed := fn(w, r, body)
		if out == nil {
			return // fn wrote an error
		}
		if changed {
			s.bump()
			if out, ok := out.(obj); ok && out["revision"] != nil {
				out["revision"] = s.revision
			}
		}
		w.Header().Set("X-HX-Revision", strconv.FormatUint(s.revision, 10))
		if str, ok := out.(string); ok {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, str)
			return
		}
		writeJSON(w, out)
	}
}

func (s *server) read(fn func(r *http.Request) any) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		out := fn(r)
		s.mu.Unlock()
		if str, ok := out.(string); ok {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, str)
			return
		}
		if out == nil {
			writeErr(w, 404, "not_found", "没有这个资源")
			return
		}
		writeJSON(w, out)
	}
}

func (s *server) routes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/status", s.read(func(*http.Request) any { return s.status() }))
	m.HandleFunc("PUT "+prefix+"/mode", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		mode, _ := b["mode"].(string)
		if mode != "rule" && mode != "global" && mode != "direct" {
			writeErr(w, 400, "bad_mode", "mode 只能是 rule / global / direct")
			return nil, false
		}
		s.mode = mode
		return s.status(), true
	}))
	m.HandleFunc("PUT "+prefix+"/tun", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		on, _ := b["enabled"].(bool)
		if on && s.tunReason != "" {
			writeErr(w, 409, "tun_unavailable", s.tunReason)
			return nil, false
		}
		if on && len(s.foreign) > 0 {
			writeErr(w, 409, "tun_unavailable", "发现外来 TUN: "+strings.Join(s.foreign, ", "))
			return nil, false
		}
		s.tun = on
		return s.status(), true
	}))
	m.HandleFunc("PUT "+prefix+"/system-proxy", s.write(func(_ http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		s.sysProxy, _ = b["enabled"].(bool)
		return s.status(), true
	}))
	s.profileRoutes(m)
	s.groupRoutes(m)
	s.groupEditRoutes(m)
	m.HandleFunc("GET "+prefix+"/connections", s.read(func(*http.Request) any { return s.connections() }))
	m.HandleFunc("DELETE "+prefix+"/connections/{id}", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		id := r.PathValue("id")
		for i, c := range s.conns {
			if c.ID == id {
				s.conns = append(s.conns[:i], s.conns[i+1:]...)
				return obj{}, false
			}
		}
		writeErr(w, 404, "not_found", "连接不存在")
		return nil, false
	}))
	m.HandleFunc("DELETE "+prefix+"/connections", s.write(func(http.ResponseWriter, *http.Request, obj) (any, bool) {
		s.conns = s.conns[:0]
		return obj{}, false
	}))
	m.HandleFunc("GET "+prefix+"/rules", s.read(func(*http.Request) any { return s.rules }))
	s.ruleRoutes(m)
	s.topologyRoutes(m)
	s.smartPickRoutes(m)
	m.HandleFunc("GET "+prefix+"/traffic", s.read(func(*http.Request) any { return s.trafficView() }))
	s.testRoutes(m)
	s.diagnoseRoutes(m)
	s.checkupRoutes(m)
	s.repinRoutes(m)
	s.ipAuditRoutes(m)
	s.boardRoutes(m)
	s.envfixRoutes(m)
	s.leakRoutes(m)
	m.HandleFunc("GET "+prefix+"/events", s.events)
	s.poolRoutes(m)
	s.cleanupRoutes(m)
	s.remoteRoutes(m)
	s.terminalRoutes(m)
	s.forwardRoutes(m)
}

// geoip answers like https://api.ip.sb/geoip for the exit of the first group's current node.
func (s *server) geoip(w http.ResponseWriter) {
	s.mu.Lock()
	now := s.groups[0].Now
	s.mu.Unlock()
	out := obj{"ip": "203.0.113.47", "country": "United States", "country_code": "US", "city": "Los Angeles",
		"isp": "Example Transit", "organization": "Example Transit LLC", "asn": 64500, "timezone": "America/Los_Angeles"}
	switch {
	case strings.Contains(now, "香港"):
		out["ip"], out["country"], out["country_code"], out["city"], out["timezone"] = "198.51.100.23", "Hong Kong", "HK", "Hong Kong", "Asia/Hong_Kong"
	case strings.Contains(now, "日本"):
		out["ip"], out["country"], out["country_code"], out["city"], out["timezone"] = "192.0.2.88", "Japan", "JP", "Tokyo", "Asia/Tokyo"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(out)
}
