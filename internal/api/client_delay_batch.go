package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
)

// delayBatchBodyLimit fits clientprofile.MaxDelayBatch names of node length.
const delayBatchBodyLimit = 4 << 20

// delayBatchEnd is the last line of a batch stream: done, or the error that
// stopped it (code as in the client error shape).
type delayBatchEnd struct {
	Done  bool            `json:"done,omitempty"`
	Error *delayBatchFail `json:"error,omitempty"`
}

type delayBatchFail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

/*
POST /proxies/delay: 一个请求测一批节点, 一行一个结果 (NDJSON), 最后一行 done 或 error
.agents/notes/implemented/feature/2026-12-19-client-latency-streaming.md
*/
func (s *Server) handleClientProxyDelays(writer http.ResponseWriter, request *http.Request) {
	var body clientprofile.DelayBatchRequest
	if err := decodeJSONBodyWithLimit(writer, request, &body, delayBatchBodyLimit); err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	flusher, ok := writer.(http.Flusher)
	if !ok {
		s.writeAPIError(writer, request, http.StatusInternalServerError, "stream_unsupported", "streaming is not supported")
		return
	}
	controller := http.NewResponseController(writer)
	encoder := json.NewEncoder(writer)
	started := false
	line := func(value any) error {
		if !started {
			started = true
			writer.Header().Set("Content-Type", "application/x-ndjson")
			writer.Header().Set("Cache-Control", "no-cache, no-store")
			writer.Header().Set("X-Accel-Buffering", "no")
			writer.WriteHeader(http.StatusOK)
		}
		_ = controller.SetWriteDeadline(time.Now().Add(clientWriteDeadline))
		if err := encoder.Encode(value); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}
	err := s.client.ProxyDelays(request.Context(), body, func(result clientprofile.DelayBatchResult) error { return line(result) })
	if !started {
		if err != nil {
			s.writeClientError(writer, request, err)
			return
		}
		_ = line(delayBatchEnd{Done: true})
		return
	}
	switch {
	case err == nil:
		_ = line(delayBatchEnd{Done: true})
	case errors.Is(err, context.Canceled), request.Context().Err() != nil:
		// the caller went; nobody reads a last line
	case errors.Is(err, clientprofile.ErrDataplaneNotReady), errors.Is(err, mihomo.ErrNotRunning):
		_ = line(delayBatchEnd{Error: &delayBatchFail{Code: "dataplane_not_running", Message: "the data plane is not running"}})
	default:
		s.logger.ErrorContext(request.Context(), "client delay batch failed", "request_id", requestID(request), "error", err)
		_ = line(delayBatchEnd{Error: &delayBatchFail{Code: "internal_error", Message: "operation failed"}})
	}
}
