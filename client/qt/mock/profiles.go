package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (s *server) profileRoutes(m *http.ServeMux) {
	m.HandleFunc("GET "+prefix+"/profiles", s.read(func(*http.Request) any { return s.profilesView() }))
	m.HandleFunc("POST "+prefix+"/profiles", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		name, _ := b["name"].(string)
		typ, _ := b["type"].(string)
		if name == "" || (typ != "remote" && typ != "local") {
			writeErr(w, 400, "bad_request", "需要 name 与 type (remote / local)")
			return nil, false
		}
		p := &profile{ID: fmt.Sprintf("p_%d", s.nextID), Name: name, Type: typ, UpdatedAt: time.Now().UTC().Format(time.RFC3339)}
		s.nextID++
		if typ == "remote" {
			u, _ := b["url"].(string)
			if len(u) > 24 {
				u = u[:24] + "…"
			}
			p.URLMasked = u
			if v, ok := b["autoUpdateMinutes"].(float64); ok {
				p.AutoUpdateMinutes = int(v)
			}
		} else {
			p.content, _ = b["content"].(string)
		}
		s.profiles = append(s.profiles, p)
		return p, true
	}))
	m.HandleFunc("PUT "+prefix+"/profiles/active", s.write(func(w http.ResponseWriter, _ *http.Request, b obj) (any, bool) {
		id, _ := b["id"].(string)
		p := s.profileByID(id)
		if p == nil {
			writeErr(w, 404, "not_found", "没有这个配置")
			return nil, false
		}
		if strings.Contains(p.content, "INVALID") {
			writeErr(w, 422, "compile_failed", "编译失败: 配置含 INVALID, 已回滚")
			return nil, false
		}
		s.active = id
		s.publishGroups() // like hx-pxyd after an apply: the groups (hidden ones differ per profile)
		return s.status(), true
	}))
	m.HandleFunc("PUT "+prefix+"/profiles/{id}", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		p := s.profileByID(r.PathValue("id"))
		if p == nil {
			writeErr(w, 404, "not_found", "没有这个配置")
			return nil, false
		}
		if v, ok := b["name"].(string); ok && v != "" {
			p.Name = v
		}
		if v, ok := b["autoUpdateMinutes"].(float64); ok {
			p.AutoUpdateMinutes = int(v)
		}
		return p, true
	}))
	m.HandleFunc("DELETE "+prefix+"/profiles/{id}", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		id := r.PathValue("id")
		if id == s.active {
			writeErr(w, 409, "profile_active", "不能删除正在使用的配置")
			return nil, false
		}
		for i, p := range s.profiles {
			if p.ID == id {
				s.profiles = append(s.profiles[:i], s.profiles[i+1:]...)
				return obj{}, true
			}
		}
		writeErr(w, 404, "not_found", "没有这个配置")
		return nil, false
	}))
	m.HandleFunc("POST "+prefix+"/profiles/{id}/refresh", s.write(func(w http.ResponseWriter, r *http.Request, _ obj) (any, bool) {
		p := s.profileByID(r.PathValue("id"))
		if p == nil {
			writeErr(w, 404, "not_found", "没有这个配置")
			return nil, false
		}
		if p.Type == "remote" && p.ID != "p_2" {
			p.UpdatedAt, p.LastError = time.Now().UTC().Format(time.RFC3339), ""
		}
		return p, true
	}))
	m.HandleFunc("GET "+prefix+"/profiles/{id}/content", s.read(func(r *http.Request) any {
		if p := s.profileByID(r.PathValue("id")); p != nil {
			return p.content
		}
		return nil
	}))
	m.HandleFunc("GET "+prefix+"/enhancements/{scope}/{kind}", s.read(func(r *http.Request) any {
		return s.enh[r.PathValue("scope")+"/"+r.PathValue("kind")]
	}))
	m.HandleFunc("PUT "+prefix+"/enhancements/{scope}/{kind}", s.write(func(w http.ResponseWriter, r *http.Request, b obj) (any, bool) {
		text, _ := b["_raw"].(string)
		if i := strings.Index(text, "INVALID"); i >= 0 {
			line := strings.Count(text[:i], "\n") + 1
			writeErr(w, 422, "compile_failed", fmt.Sprintf("第 %d 行: 未知字段 INVALID (%s 增强编译失败, 未保存)", line, r.PathValue("kind")))
			return nil, false
		}
		s.enh[r.PathValue("scope")+"/"+r.PathValue("kind")] = text
		return obj{}, true
	}))
	m.HandleFunc("POST "+prefix+"/import/verge", s.write(func(http.ResponseWriter, *http.Request, obj) (any, bool) {
		if !s.imported {
			s.imported = true
			// nearly used up and expiring within a week: the card's amber states
			usage := obj{"upload": int64(2 << 30), "download": int64(90 << 30), "total": int64(100 << 30),
				"expire": time.Now().UTC().Add(5*24*time.Hour + time.Hour).Format(time.RFC3339)}
			s.profiles = append(s.profiles, &profile{ID: fmt.Sprintf("p_%d", s.nextID), Name: "Verge · 机场A", Type: "remote",
				URLMasked: "https://airport-a.example/…", UpdatedAt: time.Now().UTC().Format(time.RFC3339), AutoUpdateMinutes: 1440, Usage: &usage})
			s.nextID++
		}
		return obj{"profiles": 2, "enhancements": 11, "active": s.active, "skipped": []string{"script 增强 R7xYz: 引用了 Verge 专有 API, 已跳过"}}, true
	}))
}
