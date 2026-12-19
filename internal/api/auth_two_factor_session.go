package api

import (
	"net/http"
	"time"
)

// twoFactorSessionResponse is the session POST /api/v1/auth/2fa/session opens:
// a cookie value whose two-factor window is already open, and the CSRF token
// its writes need. Only an API-key caller (a desktop daemon managing this
// server, docs/CLIENT_API.md §7.4) receives one.
type twoFactorSessionResponse struct {
	Token     string    `json:"token"`
	CSRFToken string    `json:"csrf_token"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s *Server) handleAuthTwoFactorSession(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodPost {
		methodNotAllowed(writer, request, http.MethodPost)
		return
	}
	key := apiKeyToken(request)
	if key == "" {
		s.writeAPIError(writer, request, http.StatusForbidden, "two_factor_session_requires_api_key",
			"a browser session verifies two-factor with /api/v1/auth/2fa/verify")
		return
	}
	var body struct {
		Code string `json:"code"`
	}
	if err := decodeJSONBody(writer, request, &body); err != nil {
		s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	session, err := s.auth.OpenTwoFactorSession(request.Context(), key, clientAddress(request), body.Code)
	if err != nil {
		s.handleError(writer, request, err)
		return
	}
	writer.Header().Set("Cache-Control", "no-store")
	writeJSON(writer, http.StatusCreated, twoFactorSessionResponse{
		Token: session.Token, CSRFToken: session.CSRFToken, ExpiresAt: session.ExpiresAt,
	})
}
