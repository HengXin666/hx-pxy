package api

import (
	"context"
	"net/http"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
)

// handleClientUsage is GET /usage?window=15m|1h|24h (CLIENT_API §3.4.2).
/*
用量接口按窗口汇总, 服务名由 Listener 映射
.agents/notes/implemented/feature/2026-12-29-client-usage-ledger.md
*/
func (s *Server) handleClientUsage(writer http.ResponseWriter, request *http.Request) {
	window, err := usage.ParseWindow(request.URL.Query().Get("window"))
	if err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	view, err := s.client.Usage(request.Context(), window)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.nameServices(request.Context(), &view)
	s.writeClientJSON(writer, http.StatusOK, view)
}

// nameServices labels the consumers that came in through an hx-pxy listener with the listener's name.
func (s *Server) nameServices(ctx context.Context, view *clientprofile.UsageView) {
	if s.listeners == nil {
		return
	}
	listeners, err := s.listeners.List(ctx)
	if err != nil {
		return
	}
	names := make(map[string]string, len(listeners))
	for _, listener := range listeners {
		names[mihomo.ListenerInboundName(listener.ID)] = listener.Name
	}
	for index := range view.Consumers {
		consumer := &view.Consumers[index]
		if name, known := names[consumer.Inbound]; known && consumer.Kind == usage.KindService && name != "" {
			consumer.Label = name
		}
	}
}
