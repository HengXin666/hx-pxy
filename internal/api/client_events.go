package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/proxylog"
)

const (
	clientHeartbeat     = 15 * time.Second
	clientSampleEvery   = time.Second
	clientWriteDeadline = 30 * time.Second
)

// WithClientLogs feeds the `log` topic of the client event stream.
func WithClientLogs(logs ProxyLogService) Option {
	return func(server *Server) error {
		server.clientLogs = logs
		return nil
	}
}

type clientTopics struct {
	state, traffic, connections, groups, groupsSummary, groupsDelta, logs, forwards bool
}

func (t clientTopics) anyGroups() bool { return t.groups || t.groupsSummary || t.groupsDelta }

func parseClientTopics(raw string) (clientTopics, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "state,traffic"
	}
	var topics clientTopics
	for _, topic := range strings.Split(raw, ",") {
		switch strings.TrimSpace(topic) {
		case "state":
			topics.state = true
		case "traffic":
			topics.traffic = true
		case "connections":
			topics.connections = true
		case "groups":
			topics.groups = true
		case "groups.summary":
			topics.groupsSummary = true
		case "groups.delta":
			topics.groupsDelta = true
		case "log", "logs":
			topics.logs = true
		case "forwards":
			topics.forwards = true
		case "":
		default:
			return clientTopics{}, errors.New("unknown topic " + strings.TrimSpace(topic))
		}
	}
	return topics, nil
}

type clientLogEvent struct {
	Time    time.Time `json:"time"`
	Level   string    `json:"level"`
	Source  string    `json:"source"`
	Message string    `json:"message"`
}

// handleClientEvents is GET /events (CLIENT_API §4). This handler goroutine
// is the stream's only owner: change signals arrive on coalescing channels,
// samples on one ticker, and everything ends with the request context or
// server shutdown (after a `restarting` event).
func (s *Server) handleClientEvents(writer http.ResponseWriter, request *http.Request) {
	topics, err := parseClientTopics(request.URL.Query().Get("topics"))
	if err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	flusher, ok := writer.(http.Flusher)
	if !ok {
		s.writeAPIError(writer, request, http.StatusInternalServerError, "stream_unsupported", "streaming is not supported")
		return
	}
	subscription, err := s.client.Subscribe()
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	defer subscription.Close()
	ctx := request.Context()
	var logs <-chan proxylog.Event
	if topics.logs && s.clientLogs != nil {
		// The log stream is optional: a busy log service leaves the other
		// topics running instead of refusing the whole stream.
		if channel, err := s.clientLogs.Subscribe(ctx, proxylog.Filter{}); err == nil {
			logs = channel
		}
	}
	var forwards <-chan struct{}
	if topics.forwards && s.forwards != nil {
		forwardSubscription, err := s.forwards.Subscribe()
		if err != nil {
			s.writeForwardError(writer, request, err)
			return
		}
		defer forwardSubscription.Close()
		forwards = forwardSubscription.C
	}
	writer.Header().Set("Content-Type", "text/event-stream")
	writer.Header().Set("Cache-Control", "no-cache, no-store")
	writer.Header().Set("Connection", "keep-alive")
	writer.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(writer)
	send := func(chunk []byte) bool {
		_ = controller.SetWriteDeadline(time.Now().Add(clientWriteDeadline))
		if _, err := writer.Write(chunk); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	emit := func(name string, value any) bool {
		chunk, err := encodeEvent(name, value)
		if err != nil {
			return false
		}
		return send(chunk)
	}
	sendState := func() bool {
		status, err := s.client.Status(ctx)
		if err != nil {
			return ctx.Err() == nil
		}
		return emit("state", status)
	}
	groups := streamGroups{topics: topics, emit: emit, send: send}
	// fresh reads the data plane now instead of taking the frame of the
	// last change: a stream opening wants what Mihomo has at this moment.
	sendGroups := func(fresh bool) bool {
		frame, err := s.clientGroups.frame(ctx, fresh)
		if err != nil {
			return ctx.Err() == nil
		}
		return groups.push(frame)
	}
	sendForwards := func() bool {
		list, err := s.forwardList(ctx)
		if err != nil {
			return ctx.Err() == nil
		}
		return emit("forwards", list)
	}
	// The first state event always goes out, whatever the topics.
	if !sendState() {
		return
	}
	if forwards != nil && !sendForwards() {
		return
	}
	// groups.delta opens with the whole list; the other group topics wait for a change.
	if topics.groupsDelta && !sendGroups(true) {
		return
	}
	var samples <-chan time.Time
	if topics.traffic || topics.connections {
		ticker := time.NewTicker(clientSampleEvery)
		defer ticker.Stop()
		samples = ticker.C
	}
	heartbeat := time.NewTicker(clientHeartbeat)
	defer heartbeat.Stop()
	stopping := s.shuttingDown()
	for {
		select {
		case <-ctx.Done():
			return
		case <-stopping:
			send([]byte(restartingEvent))
			return
		case <-subscription.State:
			if topics.state && !sendState() {
				return
			}
		case <-subscription.Groups:
			if topics.anyGroups() && !sendGroups(false) {
				return
			}
		case <-forwards:
			if !sendForwards() {
				return
			}
		case <-samples:
			if !s.sendClientSamples(ctx, topics, emit) {
				return
			}
		case event, open := <-logs:
			if !open {
				logs = nil
				continue
			}
			if !emit("log", clientLogEvent{Time: event.Timestamp, Level: event.Level, Source: "dataplane", Message: event.Message}) {
				return
			}
		case <-heartbeat.C:
			if !send([]byte(": heartbeat\n\n")) {
				return
			}
		}
	}
}

func (s *Server) sendClientSamples(ctx context.Context, topics clientTopics, emit func(string, any) bool) bool {
	if topics.traffic {
		traffic, err := s.client.Traffic(ctx)
		if err != nil {
			// A stopped data plane moves nothing.
			traffic = clientprofile.Traffic{}
		}
		if !emit("traffic", traffic) {
			return false
		}
	}
	if topics.connections {
		snapshot, err := s.client.Connections(ctx)
		if err != nil {
			return ctx.Err() == nil
		}
		return emit("connections", snapshot)
	}
	return true
}
