package api

import (
	"net/http"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// 出口 IP 验货 (CLIENT_API §3.12, docs/IP_QUALITY.md): batches through the
// probe, stored reports and their tags, and the owner's write-only keys

/*
出口 IP 验货单: 类型与质量分开裁决, 每条发现带来源与时间, 经节点探测
.agents/notes/implemented/feature/2026-12-29-ip-quality.md
*/
func (s *Server) ipAuditRoutes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/ip-audit", s.handleClientIPAudits)
	mux.HandleFunc("GET "+prefix+"/ip-audit/report", s.handleClientIPAuditReport)
	mux.HandleFunc("POST "+prefix+"/ip-audit/runs", s.handleClientStartIPAudit)
	mux.HandleFunc("GET "+prefix+"/ip-audit/runs/{id}", s.handleClientIPAuditRun)
	mux.HandleFunc("DELETE "+prefix+"/ip-audit/runs/{id}", s.handleClientCancelIPAudit)
	mux.HandleFunc("GET "+prefix+"/ip-audit/keys", s.handleClientIPAuditKeys)
	mux.HandleFunc("PUT "+prefix+"/ip-audit/keys", s.handleClientSetIPAuditKeys)
	mux.HandleFunc("GET "+prefix+"/ip-audit/classes", s.handleClientIPAuditClasses)
	mux.HandleFunc("GET "+prefix+"/ip-audit/auto", s.handleClientIPAutoAudit)
	mux.HandleFunc("PUT "+prefix+"/ip-audit/auto", s.handleClientSetIPAutoAudit)
	mux.HandleFunc("POST "+prefix+"/ip-audit/auto/run", s.handleClientRunIPAutoAudit)
}

func (s *Server) handleClientIPAudits(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	summaries, err := s.client.IPAudits(request.Context(), query.Get("tag"), query.Get("class"))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, summaries)
}

func (s *Server) handleClientIPAuditReport(writer http.ResponseWriter, request *http.Request) {
	report, err := s.client.IPAuditReport(request.Context(), request.URL.Query().Get("node"))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, report)
}

func (s *Server) handleClientStartIPAudit(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.IPAuditRequest
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	run, err := s.client.StartIPAudit(request.Context(), body)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusAccepted, run)
}

func (s *Server) handleClientIPAuditRun(writer http.ResponseWriter, request *http.Request) {
	run, err := s.client.IPAuditRun(request.PathValue("id"))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, run)
}

func (s *Server) handleClientCancelIPAudit(writer http.ResponseWriter, request *http.Request) {
	run, err := s.client.CancelIPAudit(request.PathValue("id"))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, run)
}

func (s *Server) handleClientIPAuditKeys(writer http.ResponseWriter, request *http.Request) {
	state, err := s.client.IPAuditKeys(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, state)
}

func (s *Server) handleClientSetIPAuditKeys(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.IPAuditKeysUpdate
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	state, err := s.client.SetIPAuditKeys(request.Context(), body)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, state)
}

// The automatic audit and its class groups (CLIENT_API §3.12)
/*
自动 IP 质量分类: 按出口去重的后台验货, 五个分类组, 标签变了才重建
.agents/notes/implemented/feature/2026-12-30-ip-auto-class.md
*/
func (s *Server) handleClientIPAuditClasses(writer http.ResponseWriter, request *http.Request) {
	classes, err := s.client.IPAuditClasses(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, classes)
}

func (s *Server) handleClientIPAutoAudit(writer http.ResponseWriter, request *http.Request) {
	status, err := s.client.IPAutoAudit(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, status)
}

func (s *Server) handleClientSetIPAutoAudit(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.IPAutoUpdate
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	status, err := s.client.SetIPAutoAudit(request.Context(), body)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, status)
}

func (s *Server) handleClientRunIPAutoAudit(writer http.ResponseWriter, request *http.Request) {
	s.client.RunIPAutoAudit()
	status, err := s.client.IPAutoAudit(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusAccepted, status)
}
