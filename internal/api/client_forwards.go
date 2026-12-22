package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/portforward"
)

// ForwardService is the SSH port forward service (internal/portforward).
type ForwardService interface {
	List(context.Context) ([]portforward.View, error)
	Create(context.Context, portforward.Input) (portforward.View, error)
	Update(context.Context, string, portforward.Input) (portforward.View, error)
	Delete(context.Context, string) error
	Restart(context.Context, string) (portforward.View, error)
	ScanSystemd(context.Context) ([]portforward.Candidate, error)
	AdoptSystemd(context.Context, []string) ([]portforward.AdoptResult, error)
	ReleaseSystemd(context.Context, string) error
	Subscribe() (*portforward.Subscription, error)
}

// RevisionGuard runs a change under the client revision (CLIENT_API §2):
// If-Match is checked and the revision bumped as one step.
type RevisionGuard interface {
	Revise(expected *uint64, change func() error) error
}

// WithForwards registers /api/v1/client/forwards (CLIENT_API §3.8); it
// needs WithClient, whose revision the writes move.
/*
端口映射由守护进程托管 ssh -N -L, 可接管 systemd 用户单元
.agents/notes/implemented/feature/2026-12-22-port-forwards-backend.md
*/
func WithForwards(service ForwardService, guard RevisionGuard) Option {
	return func(server *Server) error {
		if service == nil || guard == nil {
			return errors.New("port forward service and revision guard are required")
		}
		server.forwards, server.forwardGuard = service, guard
		return nil
	}
}

func (s *Server) forwardRoutes(mux *http.ServeMux) {
	if s.forwards == nil {
		return
	}
	p := strings.TrimSuffix(ClientPrefix, "/") + "/forwards"
	mux.HandleFunc("GET "+p, s.handleListForwards)
	mux.HandleFunc("POST "+p, s.handleCreateForward)
	mux.HandleFunc("PUT "+p+"/{id}", s.handleUpdateForward)
	mux.HandleFunc("DELETE "+p+"/{id}", s.handleDeleteForward)
	mux.HandleFunc("POST "+p+"/{id}/restart", s.handleRestartForward)
	mux.HandleFunc("POST "+p+"/{id}/release-systemd", s.handleReleaseForward)
	mux.HandleFunc("POST "+p+"/import-systemd", s.handleScanForwardUnits)
	mux.HandleFunc("POST "+p+"/adopt-systemd", s.handleAdoptForwardUnits)
}

type forwardList struct {
	Forwards []portforward.View `json:"forwards"`
}

func (s *Server) forwardList(ctx context.Context) (forwardList, error) {
	views, err := s.forwards.List(ctx)
	return forwardList{Forwards: views}, err
}

func (s *Server) handleListForwards(writer http.ResponseWriter, request *http.Request) {
	list, err := s.forwardList(request.Context())
	if err != nil {
		s.writeForwardError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, list)
}

// reviseForwards runs one forward write under If-Match and the revision.
func (s *Server) reviseForwards(writer http.ResponseWriter, request *http.Request, change func() error) bool {
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return false
	}
	if err := s.forwardGuard.Revise(expected, change); err != nil {
		s.writeForwardError(writer, request, err)
		return false
	}
	return true
}

func (s *Server) handleCreateForward(writer http.ResponseWriter, request *http.Request) {
	var input portforward.Input
	if !s.decodeClientBody(writer, request, &input) {
		return
	}
	var view portforward.View
	if s.reviseForwards(writer, request, func() (err error) {
		view, err = s.forwards.Create(request.Context(), input)
		return err
	}) {
		s.writeClientJSON(writer, http.StatusCreated, view)
	}
}

func (s *Server) handleUpdateForward(writer http.ResponseWriter, request *http.Request) {
	var input portforward.Input
	if !s.decodeClientBody(writer, request, &input) {
		return
	}
	var view portforward.View
	if s.reviseForwards(writer, request, func() (err error) {
		view, err = s.forwards.Update(request.Context(), request.PathValue("id"), input)
		return err
	}) {
		s.writeClientJSON(writer, http.StatusOK, view)
	}
}

func (s *Server) handleDeleteForward(writer http.ResponseWriter, request *http.Request) {
	if s.reviseForwards(writer, request, func() error {
		return s.forwards.Delete(request.Context(), request.PathValue("id"))
	}) {
		s.writeClientNoContent(writer)
	}
}

// handleRestartForward restarts ssh; the stored forward does not change,
// so it takes no If-Match and leaves the revision.
func (s *Server) handleRestartForward(writer http.ResponseWriter, request *http.Request) {
	view, err := s.forwards.Restart(request.Context(), request.PathValue("id"))
	if err != nil {
		s.writeForwardError(writer, request, err)
		return
	}
	s.writeClientJSON(writer, http.StatusOK, view)
}

// handleScanForwardUnits lists systemd user units hx-pxyd could take over.
// actionable counts the supported ones that run or start at login, the
// number a front end offers to adopt.
func (s *Server) handleScanForwardUnits(writer http.ResponseWriter, request *http.Request) {
	candidates, err := s.forwards.ScanSystemd(request.Context())
	if err != nil {
		s.writeForwardError(writer, request, err)
		return
	}
	actionable := 0
	for _, candidate := range candidates {
		if candidate.Supported && (candidate.Active || candidate.UnitEnabled) {
			actionable++
		}
	}
	s.writeClientJSON(writer, http.StatusOK, map[string]any{"candidates": candidates, "actionable": actionable})
}

// handleAdoptForwardUnits takes units over. Adoption waits on ssh and
// systemctl, so it checks If-Match up front instead of holding the revision
// lock, and bumps the revision once when any unit was adopted.
func (s *Server) handleAdoptForwardUnits(writer http.ResponseWriter, request *http.Request) {
	var body struct {
		Units []string `json:"units"`
	}
	if !s.decodeClientBody(writer, request, &body) || !s.forwardRevisionMatches(writer, request) {
		return
	}
	results, err := s.forwards.AdoptSystemd(request.Context(), body.Units)
	if err != nil {
		s.writeForwardError(writer, request, err)
		return
	}
	for _, result := range results {
		if result.OK {
			_ = s.forwardGuard.Revise(nil, func() error { return nil })
			break
		}
	}
	s.writeClientJSON(writer, http.StatusOK, map[string]any{"results": results})
}

// handleReleaseForward hands an adopted forward's port back to its unit.
func (s *Server) handleReleaseForward(writer http.ResponseWriter, request *http.Request) {
	if !s.forwardRevisionMatches(writer, request) {
		return
	}
	if err := s.forwards.ReleaseSystemd(request.Context(), request.PathValue("id")); err != nil {
		s.writeForwardError(writer, request, err)
		return
	}
	_ = s.forwardGuard.Revise(nil, func() error { return nil })
	s.writeClientNoContent(writer)
}

func (s *Server) forwardRevisionMatches(writer http.ResponseWriter, request *http.Request) bool {
	expected, ok := s.clientRevision(writer, request)
	if !ok {
		return false
	}
	if expected != nil && *expected != s.client.Revision() {
		s.writeClientError(writer, request, clientprofile.ErrRevisionConflict)
		return false
	}
	return true
}

// writeForwardError maps the port forward errors to stable codes and
// leaves the rest to writeClientError.
func (s *Server) writeForwardError(writer http.ResponseWriter, request *http.Request, err error) {
	switch {
	case errors.Is(err, portforward.ErrNotFound):
		s.writeClientError(writer, request, clientprofile.ErrNotFound)
	case errors.Is(err, portforward.ErrInvalid):
		s.writeClientError(writer, request, invalidRequest(err))
	case errors.Is(err, portforward.ErrPortTaken):
		s.writeClientAPIError(writer, request, http.StatusConflict, "forward_port_taken", err.Error())
	case errors.Is(err, portforward.ErrTooMany):
		s.writeClientAPIError(writer, request, http.StatusConflict, "too_many_forwards", err.Error())
	case errors.Is(err, portforward.ErrTooManySubscribers):
		s.writeClientError(writer, request, clientprofile.ErrTooManySubscribers)
	default:
		s.writeClientError(writer, request, err)
	}
}

func (s *Server) writeClientAPIError(writer http.ResponseWriter, request *http.Request, status int, code, message string) {
	writer.Header().Set("X-HX-Revision", strconv.FormatUint(s.client.Revision(), 10))
	s.writeAPIError(writer, request, status, code, message)
}
