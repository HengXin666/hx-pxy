package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// handleClientMultiSpeedTest is GET /speedtest/multi (SSE, #253): `start`,
// one `destination` per target, then `done` with the summary. Errors before
// the test starts are plain JSON errors; after it they are an `error`
// event. Closing the stream cancels the test.
func (s *Server) handleClientMultiSpeedTest(writer http.ResponseWriter, request *http.Request) {
	query := request.URL.Query()
	maxBytes, _ := strconv.ParseInt(query.Get("maxBytesPerDest"), 10, 64)
	maxSeconds, _ := strconv.Atoi(query.Get("maxSecondsPerDest"))
	maxTotal, _ := strconv.ParseInt(query.Get("maxTotalBytes"), 10, 64)
	testRequest := clientprofile.MultiSpeedRequest{Proxy: query.Get("proxy"), Mode: query.Get("mode"), Destinations: splitList(query.Get("dest")),
		URLs: query["url"], MaxBytesPerDest: maxBytes, MaxSecondsPerDest: maxSeconds, MaxTotalBytes: maxTotal}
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
	started := func(start clientprofile.MultiSpeedStart) {
		streaming = true
		writer.Header().Set("Content-Type", "text/event-stream")
		writer.Header().Set("Cache-Control", "no-cache, no-store")
		writer.Header().Set("X-Accel-Buffering", "no")
		writer.WriteHeader(http.StatusOK)
		emit("start", start)
	}
	result, err := s.client.MultiSpeedTest(ctx, testRequest, started, func(entry clientprofile.DestinationSpeed) { emit("destination", entry) })
	if !streaming {
		if err != nil {
			s.writeClientError(writer, request, err)
		}
		return
	}
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			emit("error", speedTestFailure{Code: "canceled", Message: "speed test was canceled"})
			return
		}
		emit("error", speedTestFailure{Code: "internal_error", Message: "speed test failed"})
		return
	}
	emit("done", result)
}

func splitList(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return strings.Split(value, ",")
}
