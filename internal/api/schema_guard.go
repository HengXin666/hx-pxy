package api

import (
	"net/http"
	"strings"
)

// schemaNewerExempt are the writes that stay open in schema-newer safe mode:
// signing in and out (a session is not part of the newer schema's data).
var schemaNewerExempt = map[string]bool{
	"/api/v1/auth/login":       true,
	"/api/v1/auth/logout":      true,
	"/api/v1/auth/logout-all":  true,
	"/api/v1/auth/2fa/verify":  true,
	"/api/v1/auth/2fa/session": true,
}

/*
迁移前快照与库比程序新时的只读安全模式 (#51 R8)
.agents/notes/implemented/bug-fix/2026-12-20-schema-backup-and-newer-safe-mode.md
*/
func (s *Server) schemaGuard(next http.Handler) http.Handler {
	if s.systemInfo == nil || !s.systemInfo.SchemaNewer {
		return next
	}
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(writer, request)
			return
		}
		path := request.URL.Path
		if !strings.HasPrefix(path, "/api/") || schemaNewerExempt[path] || remotePassthroughPath(path) {
			next.ServeHTTP(writer, request)
			return
		}
		s.writeAPIError(writer, request, http.StatusServiceUnavailable, "schema_newer",
			"the database was written by a newer hx-pxy; this version serves it read-only, upgrade to change settings")
	})
}
