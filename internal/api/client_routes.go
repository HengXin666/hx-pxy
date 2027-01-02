package api

import (
	"io"
	"net/http"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

const maxEnhancementBody = 1 << 20

// clientRoutes is the client API mux; it is mounted under ClientPrefix
// behind clientAuth.
func (s *Server) clientRoutes() http.Handler {
	mux := http.NewServeMux()
	p := strings.TrimSuffix(ClientPrefix, "/")
	mux.HandleFunc("GET "+p+"/status", func(w http.ResponseWriter, r *http.Request) { s.writeStatus(w, r) })
	mux.HandleFunc("PUT "+p+"/mode", s.handleClientMode)
	mux.HandleFunc("PUT "+p+"/tun", s.handleClientTUN)
	mux.HandleFunc("PUT "+p+"/tun-bypass", s.handleClientTUNBypass)
	mux.HandleFunc("PUT "+p+"/system-proxy", s.handleClientSystemProxy)
	mux.HandleFunc("PUT "+p+"/close-on-switch", s.handleClientCloseOnSwitch)
	mux.HandleFunc("PUT "+p+"/role", s.handleClientRole)
	mux.HandleFunc("POST "+p+"/diagnose", s.handleClientDiagnose)
	mux.HandleFunc("POST "+p+"/leak-check", s.handleClientLeakCheck)
	mux.HandleFunc("PUT "+p+"/strict-mode", s.handleClientStrictMode)
	mux.HandleFunc("PUT "+p+"/block-pcdn", s.handleClientBlockPCDN)
	mux.HandleFunc("PUT "+p+"/google-ai-route", s.handleClientRouteGoogleAI)
	mux.HandleFunc("GET "+p+"/explain", s.handleClientExplain)
	mux.HandleFunc("GET "+p+"/profiles", s.handleClientProfiles)
	mux.HandleFunc("POST "+p+"/profiles", s.handleClientCreateProfile)
	mux.HandleFunc("PUT "+p+"/profiles/active", s.handleClientActivate)
	mux.HandleFunc("PUT "+p+"/profiles/{id}", s.handleClientUpdateProfile)
	mux.HandleFunc("DELETE "+p+"/profiles/{id}", s.handleClientDeleteProfile)
	mux.HandleFunc("POST "+p+"/profiles/{id}/refresh", s.handleClientRefreshProfile)
	mux.HandleFunc("GET "+p+"/profiles/{id}/content", s.handleClientProfileContent)
	mux.HandleFunc("GET "+p+"/enhancements/{scope}/{kind}", s.handleClientGetEnhancement)
	mux.HandleFunc("PUT "+p+"/enhancements/{scope}/{kind}", s.handleClientPutEnhancement)
	mux.HandleFunc("POST "+p+"/import/verge", s.handleClientImportVerge)
	mux.HandleFunc("GET "+p+"/groups", s.handleClientGroups)
	mux.HandleFunc("PUT "+p+"/groups/{name}", s.handleClientSelectGroup)
	mux.HandleFunc("GET "+p+"/groups/hidden", s.handleClientHiddenGroups)
	mux.HandleFunc("GET "+p+"/groups/{name}/members", s.handleClientGroupMembers)
	mux.HandleFunc("PUT "+p+"/groups/{name}/hidden", s.handleClientSetGroupHidden)
	mux.HandleFunc("DELETE "+p+"/groups/{name}", s.handleClientDeleteGroup)
	mux.HandleFunc("POST "+p+"/groups/{name}/delay", s.handleClientGroupDelay)
	mux.HandleFunc("POST "+p+"/proxies/{name}/delay", s.handleClientProxyDelay)
	mux.Handle("POST "+p+"/proxies/delay", s.endsOnShutdown(http.HandlerFunc(s.handleClientProxyDelays)))
	mux.HandleFunc("GET "+p+"/connections", s.handleClientConnections)
	mux.HandleFunc("DELETE "+p+"/connections", s.handleClientCloseConnections)
	mux.HandleFunc("DELETE "+p+"/connections/{id}", s.handleClientCloseConnection)
	mux.HandleFunc("GET "+p+"/rules", s.handleClientRules)
	mux.HandleFunc("GET "+p+"/rules/groups", s.handleClientRuleGroups)
	mux.HandleFunc("GET "+p+"/rule-providers", s.handleClientRuleProviders)
	mux.HandleFunc("POST "+p+"/rule-providers/{name}/refresh", s.handleClientRefreshRuleProvider)
	mux.HandleFunc("POST "+p+"/groups/{name}/best", s.handleClientGroupBest)
	mux.HandleFunc("POST "+p+"/proxies/{name}/real-delay", s.handleClientRealDelay)
	mux.Handle("GET "+p+"/speedtest", s.endsOnShutdown(http.HandlerFunc(s.handleClientSpeedTest)))
	mux.Handle("GET "+p+"/speedtest/multi", s.endsOnShutdown(http.HandlerFunc(s.handleClientMultiSpeedTest)))
	mux.HandleFunc("POST "+p+"/fetch-proxy", s.handleClientFetchProxy)
	mux.HandleFunc("GET "+p+"/traffic", s.handleClientTraffic)
	mux.HandleFunc("GET "+p+"/usage", s.handleClientUsage)
	mux.HandleFunc("GET "+p+"/events", s.handleClientEvents)
	s.forwardRoutes(mux)
	s.envRepairRoutes(mux)
	s.checkupRoutes(mux)
	s.repinRoutes(mux)
	s.listenerUsageRoutes(mux)
	s.ipAuditRoutes(mux, p)
	s.boardRoutes(mux, p)
	s.topologyRoutes(mux, p)
	s.speedRoutes(mux, p)
	s.smartPickRoutes(mux, p)
	mux.HandleFunc(ClientPrefix, func(w http.ResponseWriter, r *http.Request) {
		s.writeClientError(w, r, clientprofile.ErrNotFound)
	})
	return mux
}

func (s *Server) handleClientMode(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Mode clientprofile.Mode `json:"mode"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.SetMode(request.Context(), body.Mode, expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

func (s *Server) handleClientTUN(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.SetTUN(request.Context(), body.Enabled, expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

func (s *Server) handleClientTUNBypass(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.TUNBypass
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.SetTUNBypass(request.Context(), body, expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

func (s *Server) handleClientSystemProxy(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.SetSystemProxy(request.Context(), body.Enabled, expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

// handleClientRole is PUT /role {role, confirm} (CLIENT_API §3.1).
func (s *Server) handleClientRole(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Role    clientprofile.Role `json:"role"`
		Confirm bool               `json:"confirm"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.SetRole(request.Context(), body.Role, body.Confirm, expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

func (s *Server) handleClientProfiles(writer http.ResponseWriter, request *http.Request) {
	list, err := s.client.ListProfiles(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, list)
}

func (s *Server) handleClientCreateProfile(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.CreateProfileRequest
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return
	}
	// A local profile's content can be large; the generic 64 KiB JSON cap
	// does not fit it.
	request.Body = http.MaxBytesReader(writer, request.Body, 16<<20)
	if err := decodeLargeJSON(request.Body, &body); err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	view, err := s.client.CreateProfile(request.Context(), body, expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusCreated, view)
}

func (s *Server) handleClientUpdateProfile(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.UpdateProfileRequest
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return
	}
	request.Body = http.MaxBytesReader(writer, request.Body, 16<<20)
	if err := decodeLargeJSON(request.Body, &body); err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	view, err := s.client.UpdateProfile(request.Context(), request.PathValue("id"), body, expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, view)
}

func (s *Server) handleClientDeleteProfile(writer http.ResponseWriter, request *http.Request) {
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return
	}
	if err := s.client.DeleteProfile(request.Context(), request.PathValue("id"), expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientNoContent(writer)
}

func (s *Server) handleClientRefreshProfile(writer http.ResponseWriter, request *http.Request) {
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return
	}
	view, err := s.client.RefreshProfile(request.Context(), request.PathValue("id"), expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, view)
}

func (s *Server) handleClientActivate(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	if err := s.client.ActivateProfile(request.Context(), body.ID, expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeStatus(writer, request)
}

func (s *Server) handleClientProfileContent(writer http.ResponseWriter, request *http.Request) {
	content, err := s.client.ProfileContent(request.Context(), request.PathValue("id"))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientText(writer, content)
}

func (s *Server) handleClientGetEnhancement(writer http.ResponseWriter, request *http.Request) {
	content, err := s.client.Enhancement(request.Context(), request.PathValue("scope"), clientprofile.Kind(request.PathValue("kind")))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientText(writer, []byte(content))
}

func (s *Server) handleClientPutEnhancement(writer http.ResponseWriter, request *http.Request) {
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return
	}
	content, err := io.ReadAll(io.LimitReader(request.Body, maxEnhancementBody+1))
	if err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	if len(content) > maxEnhancementBody {
		s.writeClientError(writer, request, invalidRequest(errTooLarge))
		return
	}
	if err := s.client.SaveEnhancement(request.Context(), request.PathValue("scope"),
		clientprofile.Kind(request.PathValue("kind")), string(content), expected); err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientNoContent(writer)
}

func (s *Server) handleClientImportVerge(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Dir string `json:"dir"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	result, err := s.client.ImportVerge(request.Context(), body.Dir, expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

func (s *Server) writeClientText(writer http.ResponseWriter, content []byte) {
	writer.Header().Set("Content-Type", "text/yaml; charset=utf-8")
	writer.Header().Set("Cache-Control", "no-store")
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write(content)
}
