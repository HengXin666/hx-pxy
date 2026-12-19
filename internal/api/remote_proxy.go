package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httputil"
	"strconv"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/remote"
)

// ANY /api/v1/remotes/{id}/api/{path...} forwards to the remote's
// /api/v1/{path} with its API key. Management requests only: the body is
// capped, a plain response must finish in 30 s, and an SSE response streams
// for as long as the caller reads it, flushed event by event. The remote's
// own streams send heartbeats; the passthrough adds none.

const (
	remoteBodyLimit    = 4 << 20
	remoteTimeout      = 30 * time.Second
	remoteWriteTimeout = 30 * time.Second
)

// strippedRemoteHeaders are local credentials and hop identity that must not
// reach the remote: the local token, cookies and CSRF of this daemon, and
// forwarding headers (the remote decides on its own who calls it).
var strippedRemoteHeaders = []string{
	"Authorization", "Cookie", "X-API-Key", "X-CSRF-Token",
	"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Real-IP",
}

// remotePassthroughPath reports a passthrough request path, which the write
// tracker and gzip leave alone: the remote has its own revision and encoding.
func remotePassthroughPath(path string) bool {
	rest, ok := strings.CutPrefix(path, RemotesPrefix)
	if !ok {
		return false
	}
	_, tail, _ := strings.Cut(rest, "/")
	return tail == "api" || strings.HasPrefix(tail, "api/")
}

func (s *Server) handleRemotePassthrough(writer http.ResponseWriter, request *http.Request, id string) {
	escaped := request.URL.EscapedPath()
	marker := "/" + id + "/api/"
	index := strings.Index(escaped, marker)
	if index < 0 {
		s.writeAPIError(writer, request, http.StatusNotFound, "not_found", "passthrough path is /api/v1/remotes/{id}/api/{path}")
		return
	}
	remotePath := escaped[index+len(marker):]
	if !validRemotePath(remotePath) {
		s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_remote_path", "the remote path must be a plain path under /api/v1/")
		return
	}
	first, _, _ := strings.Cut(remotePath, "/")
	if first == "auth" && !readMethod(request.Method) {
		s.writeAPIError(writer, request, http.StatusForbidden, "remote_auth_write_denied",
			"auth writes are not forwarded; change the remote's credentials on the remote itself")
		return
	}
	if request.Header.Get("Upgrade") != "" {
		s.writeAPIError(writer, request, http.StatusNotImplemented, "remote_upgrade_unsupported",
			"WebSocket passthrough (remote terminal) is not available yet")
		return
	}
	if request.ContentLength > remoteBodyLimit {
		s.writeAPIError(writer, request, http.StatusRequestEntityTooLarge, "body_too_large", "request body exceeds 4 MiB")
		return
	}
	if request.Body != nil {
		request.Body = http.MaxBytesReader(writer, request.Body, remoteBodyLimit)
	}

	endpoint, release, err := s.remotes.Dial(request.Context(), id)
	if err != nil {
		s.handleRemoteError(writer, request, err)
		return
	}
	defer release()

	callerContext := request.Context()
	ctx, cancel := context.WithCancel(callerContext)
	defer cancel()
	timeout := time.AfterFunc(remoteTimeout, cancel)
	defer timeout.Stop()

	target := endpoint.Base.JoinPath("api", "v1")
	targetPath := "/" + strings.Trim(target.EscapedPath(), "/") + "/" + remotePath
	proxy := &httputil.ReverseProxy{
		Transport: s.remotes.Transport(),
		Rewrite: func(out *httputil.ProxyRequest) {
			out.Out.URL.Scheme, out.Out.URL.Host = target.Scheme, target.Host
			out.Out.URL.Path, out.Out.URL.RawPath = "", ""
			if parsed, err := target.Parse(targetPath); err == nil {
				out.Out.URL.Path, out.Out.URL.RawPath = parsed.Path, parsed.RawPath
			}
			out.Out.URL.RawQuery = request.URL.RawQuery
			out.Out.Host = target.Host
			for _, header := range strippedRemoteHeaders {
				out.Out.Header.Del(header)
			}
			if endpoint.APIKey != "" {
				out.Out.Header.Set("Authorization", "Bearer "+endpoint.APIKey)
			}
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Del("Set-Cookie")
			if isEventStream(response.Header.Get("Content-Type")) {
				timeout.Stop()
			}
			if response.StatusCode == http.StatusUnauthorized {
				rewriteUnauthorized(response, requestID(request))
			}
			return nil
		},
		ErrorHandler: func(writer http.ResponseWriter, request *http.Request, err error) {
			var tooLarge *http.MaxBytesError
			switch {
			case errors.As(err, &tooLarge):
				s.writeAPIError(writer, request, http.StatusRequestEntityTooLarge, "body_too_large", "request body exceeds 4 MiB")
			case callerContext.Err() != nil:
				// The caller left; nobody reads an answer.
			case ctx.Err() != nil:
				s.writeAPIError(writer, request, http.StatusGatewayTimeout, "remote_timeout", "remote did not answer within 30 s")
			default:
				failure := remote.Classify(err)
				s.writeAPIError(writer, request, http.StatusBadGateway, remoteErrorCode(failure), failure.Message)
			}
		},
	}
	proxy.ServeHTTP(&deadlineWriter{ResponseWriter: writer}, request.WithContext(ctx))
}

// validRemotePath accepts a non-empty relative path without dot segments, so
// the request cannot climb out of the remote's /api/v1/.
func validRemotePath(path string) bool {
	if path == "" || strings.HasPrefix(path, "/") || strings.Contains(path, "\\") {
		return false
	}
	for _, segment := range strings.Split(path, "/") {
		lowered := strings.ToLower(segment)
		if segment == "." || segment == ".." || lowered == "%2e" || lowered == "%2e%2e" ||
			lowered == ".%2e" || lowered == "%2e." || strings.Contains(lowered, "%2f") {
			return false
		}
	}
	return true
}

func readMethod(method string) bool {
	return method == http.MethodGet || method == http.MethodHead || method == http.MethodOptions
}

func isEventStream(contentType string) bool {
	mediaType, _, _ := mime.ParseMediaType(contentType)
	return mediaType == "text/event-stream"
}

// rewriteUnauthorized turns the remote's 401 into a 502 remote_unauthorized: a 401
// on this daemon means the caller's local credential is wrong, and a client
// must not drop its local token because the remote key was refused.
func rewriteUnauthorized(response *http.Response, id string) {
	_ = response.Body.Close()
	body := fmt.Sprintf(`{"error":{"code":"remote_unauthorized","message":"remote rejected the API key","request_id":%q}}`+"\n", id)
	response.StatusCode = http.StatusBadGateway
	response.Status = strconv.Itoa(http.StatusBadGateway) + " " + http.StatusText(http.StatusBadGateway)
	response.Body = io.NopCloser(bytes.NewBufferString(body))
	response.ContentLength = int64(len(body))
	response.Header = http.Header{
		"Content-Type":   {"application/json; charset=utf-8"},
		"Content-Length": {strconv.Itoa(len(body))},
		"Cache-Control":  {"no-store"},
	}
}

// deadlineWriter extends the write deadline before each write, so a long
// SSE passthrough outlives the server's WriteTimeout while a stalled reader
// still times out.
type deadlineWriter struct {
	http.ResponseWriter
}

func (w *deadlineWriter) Write(data []byte) (int, error) {
	_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(remoteWriteTimeout))
	return w.ResponseWriter.Write(data)
}

func (w *deadlineWriter) Flush() {
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *deadlineWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
