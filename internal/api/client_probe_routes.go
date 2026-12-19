package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Client tests and rule views (CLIENT_API §3.3, §3.4, §3.5): 优选, real
// latency, the speed test stream, grouped rules and rule providers.

/*
国内与私有地址直连规则每天自动更新, 下载走订阅里最快的节点
.agents/notes/implemented/feature/2026-12-19-client-fresh-rules.md
.agents/notes/implemented/feature/2026-12-19-client-tests-and-rule-groups.md
*/
func (s *Server) handleClientGroupBest(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.DelayRequest
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	result, err := s.client.BestOfGroup(request.Context(), request.PathValue("name"), body, expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

func (s *Server) handleClientRealDelay(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.DelayRequest
	if !s.decodeClientBody(writer, request, &body) {
		return
	}
	result, err := s.client.RealDelay(request.Context(), request.PathValue("name"), body)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

func (s *Server) handleClientRuleGroups(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	groups, err := s.client.RuleGroups(request.Context(), clientprofile.RuleGroupBy(query.Get("by")), query.Get("q"))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, groups)
}

func (s *Server) handleClientRuleProviders(writer http.ResponseWriter, request *http.Request) {
	providers, err := s.client.RuleProviders(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	if providers == nil {
		providers = []clientprofile.RuleProvider{}
	}
	s.writeClientJSON(writer, http.StatusOK, providers)
}

func (s *Server) handleClientRefreshRuleProvider(writer http.ResponseWriter, request *http.Request) {
	provider, err := s.client.RefreshRuleProvider(request.Context(), request.PathValue("name"))
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, provider)
}

type speedTestFailure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// handleClientSpeedTest is GET /speedtest (SSE). Errors before the test
// starts are plain JSON errors; after it they are an `error` event. Closing
// the stream cancels the download.
func (s *Server) handleClientSpeedTest(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	maxBytes, _ := strconv.ParseInt(query.Get("maxBytes"), 10, 64)
	maxSeconds, _ := strconv.Atoi(query.Get("maxSeconds"))
	testRequest := clientprofile.SpeedTestRequest{Proxy: query.Get("proxy"), URL: query.Get("url"), MaxBytes: maxBytes, MaxSeconds: maxSeconds}
	flusher, ok := writer.(http.Flusher)
	if !ok {
		s.writeAPIError(writer, request, http.StatusInternalServerError, "stream_unsupported", "streaming is not supported")
		return
	}
	ctx, cancel := context.WithCancel(request.Context())
	defer cancel()
	controller := http.NewResponseController(writer)
	streaming := false
	emit := func(name string, value any) {
		chunk, err := encodeEvent(name, value)
		if err != nil {
			return
		}
		_ = controller.SetWriteDeadline(time.Now().Add(clientWriteDeadline))
		if _, err := writer.Write(chunk); err != nil {
			cancel()
			return
		}
		flusher.Flush()
	}
	started := func(start clientprofile.SpeedTestStart) {
		streaming = true
		writer.Header().Set("Content-Type", "text/event-stream")
		writer.Header().Set("Cache-Control", "no-cache, no-store")
		writer.Header().Set("X-Accel-Buffering", "no")
		writer.WriteHeader(http.StatusOK)
		emit("start", start)
	}
	result, err := s.client.SpeedTest(ctx, testRequest, started, func(sample clientprofile.SpeedSample) { emit("progress", sample) })
	if !streaming {
		if err != nil {
			s.writeClientError(writer, request, err)
		}
		return
	}
	if err != nil {
		var failed *clientprofile.SpeedTestError
		switch {
		case errors.As(err, &failed):
			emit("error", speedTestFailure{Code: "speedtest_failed", Message: failed.Reason})
		case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
			emit("error", speedTestFailure{Code: "canceled", Message: "speed test was canceled"})
		default:
			emit("error", speedTestFailure{Code: "internal_error", Message: "speed test failed"})
		}
		return
	}
	emit("done", result)
}

func (s *Server) handleClientFetchProxy(writer http.ResponseWriter, request *http.Request) {
	result, err := s.client.FetchProxy(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}
