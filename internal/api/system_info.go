package api

import (
	"net/http"
	"sort"
	"strconv"
	"time"
)

// GET /api/v1/system/info: what this daemon is. A desktop client reads it
// before it holds any credential to decide whether a daemon on 127.0.0.1
// serves the client layer (docs/CLIENT_UNIFY.md §4), so a local caller
// (local_auth.go localCaller) may read it without authentication; everyone
// else needs an administrator session or key as for any /api/v1/* route.

// systemInfoResponse is SystemInfo plus the live fields.
type systemInfoResponse struct {
	SystemInfo
	DataPlaneVersion string   `json:"dataplane_version,omitempty"`
	Features         []string `json:"features"`
	Revision         uint64   `json:"revision"`
	// ClientTokenFile is the absolute path of the local token, shown only to
	// local callers of a daemon with the client layer. A path is no secret;
	// the file itself is mode 0600.
	ClientTokenFile string `json:"client_token_file,omitempty"`
	// MCP is where an Agent plugs in (/api/v1/mcp); nil when no MCP tool is
	// served. It carries no secret: the token is in TokenFile.
	MCP *systemInfoMCP `json:"mcp,omitempty"`
}

// systemInfoMCP advertises the MCP endpoint. URL is built from the Host the
// caller used; TokenFile (the local token, CLIENT_API §1) only for local
// callers of a daemon with the client layer; LastCallAt is the last
// tools/call, RFC 3339, empty before the first.
type systemInfoMCP struct {
	URL        string `json:"url"`
	Auth       string `json:"auth"`
	TokenFile  string `json:"tokenFile,omitempty"`
	Skill      string `json:"skill"`
	LastCallAt string `json:"lastCallAt,omitempty"`
}

// features lists the service families this daemon registered, sorted. A
// front end shows the pages whose feature is present; "client" means the
// client layer (/api/v1/client/*) is served.
func (s *Server) features() []string {
	present := map[string]bool{
		"subscriptions":  s.subscriptions != nil,
		"nodes":          s.nodes != nil,
		"proxy-groups":   s.proxyGroups != nil,
		"listeners":      s.listeners != nil,
		"proxy-services": s.proxyServices != nil,
		"docker-access":  s.dockerAccess != nil,
		"quickstart":     s.quickstart != nil,
		"entry":          s.entry != nil,
		"residential":    s.residential != nil,
		"fleet":          s.fleet != nil,
		"traffic":        s.traffic != nil,
		"settings":       s.settings != nil,
		"routing-rules":  s.routingRules != nil,
		"overview":       s.overview != nil,
		"logs":           s.logs != nil,
		"dataplane":      s.dataplane != nil,
		"alerts":         s.alerts != nil,
		"terminal":       s.terminal != nil,
		"system-update":  s.updater != nil,
		"auth":           s.auth != nil,
		"events":         true,
		"client":         s.client != nil,
		"remotes":        s.remotes != nil,
	}
	features := make([]string, 0, len(present))
	for name, on := range present {
		if on {
			features = append(features, name)
		}
	}
	sort.Strings(features)
	return features
}

func (s *Server) handleSystemInfo(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet {
		methodNotAllowed(writer, request, http.MethodGet)
		return
	}
	response := systemInfoResponse{
		SystemInfo: *s.systemInfo,
		Features:   s.features(),
		Revision:   s.events.current(),
	}
	if response.Profile == "" {
		response.Profile = "server"
	}
	if s.dataplane != nil {
		response.DataPlaneVersion = s.dataplane.Status().Version
	}
	if s.client != nil && localCaller(request) {
		response.ClientTokenFile = s.systemInfo.ClientTokenFile
	}
	response.MCP = s.advertiseMCP(request, response.ClientTokenFile)
	writer.Header().Set("X-HX-State-Revision", strconv.FormatUint(response.Revision, 10))
	writeJSON(writer, http.StatusOK, response)
}

func (s *Server) advertiseMCP(request *http.Request, tokenFile string) *systemInfoMCP {
	if s.routingRules == nil && s.client == nil {
		return nil
	}
	scheme := "http"
	if request.TLS != nil {
		scheme = "https"
	}
	advertised := &systemInfoMCP{
		URL: scheme + "://" + request.Host + mcpPath, Auth: "bearer", TokenFile: tokenFile,
		Skill: "https://github.com/HengXin666/hx-pxy/blob/main/skills/hx-pxy/SKILL.md",
	}
	if last := s.mcpLastCall.Load(); last > 0 {
		advertised.LastCallAt = time.UnixMilli(last).UTC().Format(time.RFC3339)
	}
	return advertised
}
