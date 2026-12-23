package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The global change feed: GET /api/v1/events streams `state` events
// {revision, kind, id} after every successful write to /api/v1/*, so every
// front end (Web, Qt, a remote passthrough) learns that a resource changed
// and reloads it. It carries no resource bodies. See docs/CLIENT_API.md §4.1
// and docs/CLIENT_UNIFY.md §6.2

// EventsPath is the global event stream.
const EventsPath = "/api/v1/events"

const (
	maxEventStreams     = 32
	eventStreamBuffer   = 64
	eventsHeartbeat     = 15 * time.Second
	eventsWriteDeadline = 30 * time.Second
)

var errTooManyEventStreams = errors.New("too many open event streams")

// ChangeEvent is one `state` event. Kind "*" asks the reader to reload
// everything: it opens every stream and replaces events a slow reader lost.
type ChangeEvent struct {
	Revision uint64 `json:"revision"`
	Kind     string `json:"kind"`
	ID       string `json:"id,omitempty"`
}

// eventHub owns the revision and the open streams. Each stream has a bounded
// buffer; a reader that falls behind loses its backlog and gets one "*"
// event instead, so nothing queues without bound (AGENTS.md §5).
type eventHub struct {
	revision atomic.Uint64
	mu       sync.Mutex
	streams  map[*eventStream]struct{}
}

type eventStream struct {
	events   chan ChangeEvent
	overflow atomic.Bool
}

// newEventHub starts the revision at the wall clock in milliseconds, so a
// restarted daemon never hands out a revision a reader already saw.
/*
桌面守护进程 = 19090 上的 server 形态 hx-pxyd 加客户端层
.agents/notes/implemented/architecture/2026-12-19-client-layer-on-server.md
*/
func newEventHub(now time.Time) *eventHub {
	hub := &eventHub{streams: make(map[*eventStream]struct{})}
	hub.revision.Store(uint64(now.UnixMilli()))
	return hub
}

func (h *eventHub) current() uint64 { return h.revision.Load() }

// publish bumps the revision and signals every stream.
func (h *eventHub) publish(kind, id string) ChangeEvent {
	event := ChangeEvent{Revision: h.revision.Add(1), Kind: kind, ID: id}
	h.mu.Lock()
	defer h.mu.Unlock()
	for stream := range h.streams {
		select {
		case stream.events <- event:
		default:
			stream.overflow.Store(true)
		}
	}
	return event
}

func (h *eventHub) subscribe() (*eventStream, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.streams) >= maxEventStreams {
		return nil, nil, errTooManyEventStreams
	}
	stream := &eventStream{events: make(chan ChangeEvent, eventStreamBuffer)}
	h.streams[stream] = struct{}{}
	var once sync.Once
	return stream, func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.streams, stream)
			h.mu.Unlock()
		})
	}, nil
}

// namespaceKinds are first path segments whose second segment names the
// resource: /api/v1/client/profiles/x is kind client/profiles, id x.
var namespaceKinds = map[string]struct{}{
	"client": {}, "residential": {}, "fleet": {}, "entry": {}, "system": {}, "dataplane": {},
}

// unrecordedWrites are write routes that change no shared state: sessions,
// one-off commands and the stream itself.
var unrecordedWrites = map[string]struct{}{
	"auth": {}, "terminal": {}, "events": {}, "mcp": {}, "capabilities": {},
}

// changeOf maps a write path to its event kind and id; ok is false for a
// path that is not recorded.
func changeOf(path string) (kind, id string, ok bool) {
	rest, found := strings.CutPrefix(path, "/api/v1/")
	if !found {
		return "", "", false
	}
	segments := strings.Split(strings.Trim(rest, "/"), "/")
	if segments[0] == "" {
		return "", "", false
	}
	if _, skip := unrecordedWrites[segments[0]]; skip {
		return "", "", false
	}
	index := 1
	kind = segments[0]
	if _, namespaced := namespaceKinds[kind]; namespaced && len(segments) > 1 {
		kind += "/" + segments[1]
		index = 2
	}
	if len(segments) > index {
		id = segments[index]
	}
	return kind, id, true
}

// statusRecorder captures the status of a write; Unwrap keeps
// http.ResponseController working through it.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(data []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(data)
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// trackWrites publishes a change after every 2xx write to /api/v1/*. A
// failed write changes nothing and publishes nothing. It sits inside the
// authentication middleware, so only admitted writes count.
func (s *Server) trackWrites(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			writer.Header().Set("X-HX-State-Revision", strconv.FormatUint(s.events.current(), 10))
			next.ServeHTTP(writer, request)
			return
		}
		kind, id, ok := changeOf(request.URL.Path)
		if !ok || remotePassthroughPath(request.URL.Path) {
			next.ServeHTTP(writer, request)
			return
		}
		recorder := &statusRecorder{ResponseWriter: writer}
		next.ServeHTTP(recorder, request)
		if recorder.status >= 200 && recorder.status < 300 {
			s.events.publish(kind, id)
		}
	})
}

// handleEvents is GET /api/v1/events. This handler goroutine owns the
// stream; it ends with the request context, a failed write, or server
// shutdown (after a `restarting` event).
func (s *Server) handleEvents(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet {
		methodNotAllowed(writer, request, http.MethodGet)
		return
	}
	flusher, ok := writer.(http.Flusher)
	if !ok {
		s.writeAPIError(writer, request, http.StatusInternalServerError, "stream_unsupported", "streaming is not supported")
		return
	}
	stream, closeStream, err := s.events.subscribe()
	if err != nil {
		s.writeAPIError(writer, request, http.StatusTooManyRequests, "too_many_streams", "too many open event streams")
		return
	}
	defer closeStream()
	writer.Header().Set("Content-Type", "text/event-stream")
	writer.Header().Set("Cache-Control", "no-cache, no-store")
	writer.Header().Set("Connection", "keep-alive")
	writer.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(writer)
	send := func(chunk []byte) bool {
		_ = controller.SetWriteDeadline(time.Now().Add(eventsWriteDeadline))
		if _, err := writer.Write(chunk); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	emit := func(event ChangeEvent) bool {
		chunk, err := encodeEvent("state", event)
		return err == nil && send(chunk)
	}
	// The first event tells the reader the current revision: reload all.
	if !emit(ChangeEvent{Revision: s.events.current(), Kind: "*"}) {
		return
	}
	heartbeat := time.NewTicker(eventsHeartbeat)
	defer heartbeat.Stop()
	ctx := request.Context()
	stopping := s.shuttingDown()
	for {
		select {
		case <-ctx.Done():
			return
		case <-stopping:
			send([]byte(restartingEvent))
			return
		case event := <-stream.events:
			if stream.overflow.Swap(false) {
				// Events were dropped: drain and ask for a full reload.
				for len(stream.events) > 0 {
					<-stream.events
				}
				event = ChangeEvent{Revision: s.events.current(), Kind: "*"}
			}
			if !emit(event) {
				return
			}
		case <-heartbeat.C:
			if !send([]byte(": heartbeat\n\n")) {
				return
			}
		}
	}
}
