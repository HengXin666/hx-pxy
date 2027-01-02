package api

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
)

// nodeBoard keeps the board of the newest group frame: building it reads every member's name for its
// region, so it is rebuilt only when the group list or the disabled list changed (CLIENT_API §3.13).
type nodeBoard struct {
	mu       sync.Mutex
	seq      uint64
	disabled string
	nodes    []board.Node
}

func (s *Server) boardRoutes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix+"/board/nodes", s.handleBoardNodes)
	mux.HandleFunc("GET "+prefix+"/board/groups", s.handleBoardGroups)
	mux.HandleFunc("POST "+prefix+"/board/batch", s.handleBoardBatch)
}

/*
节点看板: 一次读共享组列表, 按组变更缓存, 每次请求只拼用量, 验货与标签再分页
.agents/notes/implemented/feature/2026-12-30-node-board.md
*/
func (s *Server) boardNodes(ctx context.Context) ([]board.Node, error) {
	frame, err := s.clientGroups.frame(ctx, false)
	if err != nil {
		return nil, err
	}
	disabled, err := s.client.DisabledNodes(ctx)
	if err != nil {
		return nil, err
	}
	key := strings.Join(disabled, "\n")
	s.nodeBoard.mu.Lock()
	defer s.nodeBoard.mu.Unlock()
	if s.nodeBoard.nodes == nil || s.nodeBoard.seq != frame.seq || s.nodeBoard.disabled != key {
		s.nodeBoard.nodes = board.Build(frame.groups, disabled)
		s.nodeBoard.seq, s.nodeBoard.disabled = frame.seq, key
	}
	return s.nodeBoard.nodes, nil
}

// boardQuery reads the filter fields shared by GET /board/nodes and the batch filter.
type boardQuery struct {
	Q      string `json:"q"`
	Region string `json:"region"`
	// ExitCountry, Band and Grade filter on the IP audit
	ExitCountry string `json:"exitCountry"`
	Band        string `json:"band"`
	Grade       string `json:"grade"`
	Type        string `json:"type"`
	State       string `json:"state"`
	Tag         string `json:"tag"`
	Group       string `json:"group"`
	Consumer    string `json:"consumer"`
	InUse       bool   `json:"inUse"`
}

func (q boardQuery) query() board.Query {
	return board.Query{Q: q.Q, Region: q.Region, ExitCountry: q.ExitCountry, Band: q.Band, Grade: q.Grade, Type: q.Type, State: board.State(q.State), Tag: q.Tag,
		Group: q.Group, Consumer: q.Consumer, InUse: q.InUse}
}

func queryOf(request *http.Request) board.Query {
	values := request.URL.Query()
	query := boardQuery{Q: values.Get("q"), Region: values.Get("region"), ExitCountry: values.Get("exitCountry"),
		Band: values.Get("band"), Grade: values.Get("grade"), Type: values.Get("type"), State: values.Get("state"),
		Tag: values.Get("tag"), Group: values.Get("group"), Consumer: values.Get("consumer"), InUse: values.Get("inUse") == "1"}.query()
	query.Sort = values.Get("sort")
	return query
}

// handleBoardNodes is GET /board/nodes (CLIENT_API §3.13): one page of the filtered board, or with names=1
// every matched name for a batch.
func (s *Server) handleBoardNodes(writer http.ResponseWriter, request *http.Request) {
	window, err := usage.ParseWindow(request.URL.Query().Get("window"))
	if err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	nodes, err := s.boardNodes(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	joins, err := s.client.BoardJoins(request.Context(), window)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	joined := board.Join(nodes, joins)
	query := queryOf(request)
	if request.URL.Query().Get("names") == "1" {
		names, truncated := board.Names(joined, query)
		s.writeClientJSON(writer, http.StatusOK, map[string]any{"names": names, "truncated": truncated})
		return
	}
	offset, _ := strconv.Atoi(request.URL.Query().Get("offset"))
	limit, _ := strconv.Atoi(request.URL.Query().Get("limit"))
	page := board.Paginate(joined, query, offset, limit)
	keys := make([][]string, 0, 2*len(page.Items))
	for _, node := range page.Items {
		keys = append(keys, node.Consumers, node.Recent)
	}
	consumers := s.client.Consumers(keys...)
	s.nameIdentities(request.Context(), consumers)
	s.writeClientJSON(writer, http.StatusOK, struct {
		board.Page
		Window    usage.Window              `json:"window"`
		Consumers map[string]usage.Identity `json:"consumers"`
	}{page, window, consumers})
}

// handleBoardGroups is GET /board/groups: every group with health, traffic, users and the subscription.
func (s *Server) handleBoardGroups(writer http.ResponseWriter, request *http.Request) {
	window, err := usage.ParseWindow(request.URL.Query().Get("window"))
	if err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return
	}
	frame, err := s.clientGroups.frame(request.Context(), false)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	view, err := s.client.BoardGroups(request.Context(), frame.groups, window)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.nameIdentities(request.Context(), view.Consumers)
	s.writeClientJSON(writer, http.StatusOK, view)
}

// handleBoardBatch is POST /board/batch: names, or a filter the daemon resolves, and one action.
func (s *Server) handleBoardBatch(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Action string      `json:"action"`
		Names  []string    `json:"names"`
		Filter *boardQuery `json:"filter"`
		Tag    string      `json:"tag"`
		Group  string      `json:"group"`
	}
	expected, ok := s.clientRevision(writer, request)
	if !ok || !s.decodeClientBody(writer, request, &body) {
		return
	}
	names := body.Names
	if body.Filter != nil {
		if len(names) > 0 {
			s.writeClientError(writer, request, invalidRequest(errNamesAndFilter))
			return
		}
		nodes, err := s.boardNodes(request.Context())
		if err != nil {
			s.writeClientError(writer, request, err)
			return
		}
		joins, err := s.client.BoardJoins(request.Context(), usage.Window1h)
		if err != nil {
			s.writeClientError(writer, request, err)
			return
		}
		names, _ = board.Names(board.Join(nodes, joins), body.Filter.query())
	}
	result, err := s.client.BoardBatch(request.Context(), clientprofile.BoardBatchRequest{
		Action: clientprofile.BoardAction(body.Action), Names: names, Tag: body.Tag, Group: body.Group,
	}, expected)
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, result)
}

type boardError string

func (e boardError) Error() string { return string(e) }

const errNamesAndFilter = boardError("give names or filter, not both")

// nameIdentities labels the consumers that came in through an hx-pxy listener with the listener's name,
// as nameServices does for /usage.
func (s *Server) nameIdentities(ctx context.Context, consumers map[string]usage.Identity) {
	if s.listeners == nil || len(consumers) == 0 {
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
	for key, consumer := range consumers {
		if name := names[consumer.Inbound]; consumer.Kind == usage.KindService && name != "" {
			consumer.Label = name
			consumers[key] = consumer
		}
	}
}
