package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/board"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/ipaudit"
	"github.com/HengXin666/hx-pxy/internal/switchclose"
)

// The desktop client API (docs/CLIENT_API.md), registered only in the client
// profile.

// ClientPrefix is the route prefix of the client API.
const ClientPrefix = "/api/v1/client/"

// ClientService is the client profile application service.
type ClientService interface {
	Revision() uint64
	Subscribe() (*clientprofile.Subscription, error)
	GroupsGeneration() uint64
	Status(context.Context) (clientprofile.Status, error)
	SetMode(context.Context, clientprofile.Mode, *uint64) error
	SetTUN(context.Context, bool, *uint64) error
	SetTUNBypass(context.Context, clientprofile.TUNBypass, *uint64) error
	SetSystemProxy(context.Context, bool, *uint64) error
	SetCloseOnSwitch(context.Context, bool, *uint64) error
	SetSwitchClose(context.Context, switchclose.Mode, *uint64) error
	SetRole(context.Context, clientprofile.Role, bool, *uint64) error
	Diagnose(context.Context, clientprofile.DiagnoseRequest) (clientprofile.DiagnoseResult, error)
	SetStrictMode(context.Context, clientprofile.StrictMode, *uint64) error
	SetBlockPCDN(context.Context, bool, *uint64) error
	SetRouteGoogleAI(context.Context, bool, *uint64) error
	LeakCheck(context.Context) (clientprofile.LeakCheckResult, error)
	StartIPAudit(context.Context, clientprofile.IPAuditRequest) (clientprofile.IPAuditRun, error)
	IPAuditRun(id string) (clientprofile.IPAuditRun, error)
	CancelIPAudit(id string) (clientprofile.IPAuditRun, error)
	IPAudits(ctx context.Context, tag, class string) ([]clientprofile.IPAuditSummary, error)
	IPAuditReport(ctx context.Context, node string) (ipaudit.Report, error)
	IPAuditKeys(context.Context) (clientprofile.IPAuditKeyState, error)
	SetIPAuditKeys(context.Context, clientprofile.IPAuditKeysUpdate) (clientprofile.IPAuditKeyState, error)
	IPAuditClasses(context.Context) ([]clientprofile.IPAuditClass, error)
	IPAutoAudit(context.Context) (clientprofile.IPAutoStatus, error)
	SetIPAutoAudit(context.Context, clientprofile.IPAutoUpdate) (clientprofile.IPAutoStatus, error)
	RunIPAutoAudit()
	ExplainRoute(context.Context, clientprofile.ExplainRequest) (clientprofile.RouteExplanation, error)
	ListProfiles(context.Context) (clientprofile.ProfileList, error)
	CreateProfile(context.Context, clientprofile.CreateProfileRequest, *uint64) (clientprofile.ProfileView, error)
	UpdateProfile(context.Context, string, clientprofile.UpdateProfileRequest, *uint64) (clientprofile.ProfileView, error)
	DeleteProfile(context.Context, string, *uint64) error
	RefreshProfile(context.Context, string, *uint64) (clientprofile.ProfileView, error)
	ActivateProfile(context.Context, string, *uint64) error
	ProfileContent(context.Context, string) ([]byte, error)
	Enhancement(context.Context, string, clientprofile.Kind) (string, error)
	SaveEnhancement(context.Context, string, clientprofile.Kind, string, *uint64) error
	ImportVerge(context.Context, string, *uint64) (clientprofile.ImportResult, error)
	Groups(context.Context) ([]clientprofile.Group, error)
	SelectGroup(context.Context, string, string, *uint64) (clientprofile.Group, error)
	GroupDelay(context.Context, string, clientprofile.DelayRequest) (map[string]int, error)
	ProxyDelay(context.Context, string, clientprofile.DelayRequest) (int, error)
	ProxyDelays(context.Context, clientprofile.DelayBatchRequest, func(clientprofile.DelayBatchResult) error) error
	Connections(context.Context) (clientprofile.ConnectionsSnapshot, error)
	Usage(context.Context, usage.Window) (clientprofile.UsageView, error)
	BoardJoins(context.Context, usage.Window) (board.Joins, error)
	BoardGroups(context.Context, []clientprofile.Group, usage.Window) (clientprofile.BoardGroupsView, error)
	BoardBatch(context.Context, clientprofile.BoardBatchRequest, *uint64) (clientprofile.BoardBatchResult, error)
	DisabledNodes(context.Context) ([]string, error)
	Consumers(keys ...[]string) map[string]usage.Identity
	Traffic(context.Context) (clientprofile.Traffic, error)
	CloseConnection(context.Context, string) error
	CloseConnections(context.Context) error
	Rules(context.Context) ([]clientprofile.Rule, error)
	RuleGroups(context.Context, clientprofile.RuleGroupBy, string) (clientprofile.RuleGroups, error)
	RuleProviders(context.Context) ([]clientprofile.RuleProvider, error)
	RefreshRuleProvider(context.Context, string) (clientprofile.RuleProvider, error)
	BestOfGroup(context.Context, string, clientprofile.DelayRequest, *uint64) (clientprofile.BestResult, error)
	RealDelay(context.Context, string, clientprofile.DelayRequest) (clientprofile.RealDelayResult, error)
	FetchProxy(context.Context) (clientprofile.FetchProxy, error)
	HiddenGroups(context.Context) (clientprofile.HiddenGroups, error)
	SetGroupHidden(context.Context, string, bool, *uint64) (clientprofile.HiddenGroups, error)
	DeleteGroup(context.Context, string, *uint64) (clientprofile.DeleteGroupResult, error)
	Topology(context.Context, clientprofile.TopologyQuery) (clientprofile.Topology, error)
	RetargetRule(ctx context.Context, rule, target string, expected *uint64) (clientprofile.RetargetResult, error)
	NodeGroups(context.Context) ([]clientprofile.NodeGroup, error)
	PutNodeGroup(context.Context, clientprofile.NodeGroup, *uint64) (clientprofile.NodeGroup, error)
	DeleteNodeGroup(context.Context, string, *uint64) error
	SpeedTest(context.Context, clientprofile.SpeedTestRequest, func(clientprofile.SpeedTestStart), func(clientprofile.SpeedSample)) (clientprofile.SpeedResult, error)
	MultiSpeedTest(context.Context, clientprofile.MultiSpeedRequest, func(clientprofile.MultiSpeedStart), func(clientprofile.DestinationSpeed)) (clientprofile.MultiSpeedResult, error)
	TestNodeSpeed(context.Context, string, string) (clientprofile.MultiSpeedResult, error)
	SpeedHistory(context.Context, string) ([]clientprofile.NodeSpeed, error)
	SpeedSampler(context.Context) (clientprofile.SpeedSamplerStatus, error)
	SetSpeedSampler(context.Context, clientprofile.SpeedSampleUpdate) (clientprofile.SpeedSamplerStatus, error)
	RunSpeedSampler()
	SmartPick(context.Context) (clientprofile.SmartPickView, error)
	SetSmartSlot(context.Context, string, bool) (clientprofile.SmartSlot, error)
	UnpinSmartSlot(context.Context, string) (clientprofile.SmartSlot, error)
}

// WithClient registers /api/v1/client/* with the local bearer token.
/*
客户端形态后端: Clash profile 合并进 hx-pxy 自己的数据面文档
.agents/notes/implemented/architecture/2026-12-19-client-profile-backend.md
.agents/notes/implemented/feature/2026-12-19-client-group-hide-delete.md
.agents/notes/implemented/feature/2026-12-20-client-tun-bypass.md
*/
func WithClient(service ClientService, token string) Option {
	return func(server *Server) error {
		if service == nil {
			return errors.New("client service is required")
		}
		if len(strings.TrimSpace(token)) < 32 {
			return errors.New("client token is required")
		}
		server.client = service
		server.clientGroups = newGroupsFeed(service.Groups, service.GroupsGeneration)
		server.clientToken = strings.TrimSpace(token)
		return nil
	}
}

// clientAuth admits loopback callers with the local token or an
// administrator session (CLIENT_API §1); the general requireAuth leaves the
// client prefix to this check.
func (s *Server) clientAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("X-HX-Revision", strconv.FormatUint(s.client.Revision(), 10))
		if !loopbackRemote(request.RemoteAddr) {
			s.writeAPIError(writer, request, http.StatusForbidden, "loopback_only", "the client API only accepts local callers")
			return
		}
		// A relayed request (forwarding headers) is never local, so the
		// token alone does not admit it (local_auth.go).
		if token := bearerToken(request); token != "" && localCaller(request) &&
			subtle.ConstantTimeCompare([]byte(token), []byte(s.clientToken)) == 1 {
			next.ServeHTTP(writer, request)
			return
		}
		if s.auth == nil {
			s.writeAPIError(writer, request, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return
		}
		session, err := s.auth.Authenticate(request.Context(), sessionToken(request))
		if err != nil {
			s.writeAPIError(writer, request, http.StatusUnauthorized, "unauthenticated", "authentication required")
			return
		}
		switch request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if session.CSRFToken != "" && request.Header.Get("X-CSRF-Token") != session.CSRFToken {
				s.writeAPIError(writer, request, http.StatusForbidden, "csrf_token_mismatch", "missing or invalid CSRF token")
				return
			}
		}
		next.ServeHTTP(writer, request)
	})
}

func bearerToken(request *http.Request) string {
	authorization := strings.TrimSpace(request.Header.Get("Authorization"))
	const scheme = "Bearer "
	if len(authorization) > len(scheme) && strings.EqualFold(authorization[:len(scheme)], scheme) {
		return strings.TrimSpace(authorization[len(scheme):])
	}
	return ""
}

func loopbackRemote(remoteAddr string) bool {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// ifMatch reads If-Match; nil when absent.
func ifMatch(request *http.Request) (*uint64, error) {
	raw := strings.Trim(strings.TrimSpace(request.Header.Get("If-Match")), `"`)
	raw = strings.TrimPrefix(raw, "W/")
	raw = strings.Trim(raw, `"`)
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.ParseUint(raw, 10, 64)
	if err != nil {
		return nil, errors.New("If-Match must be a revision number")
	}
	return &value, nil
}

func (s *Server) writeClientJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("X-HX-Revision", strconv.FormatUint(s.client.Revision(), 10))
	writeJSON(writer, status, value)
}

func (s *Server) writeClientNoContent(writer http.ResponseWriter) {
	writer.Header().Set("X-HX-Revision", strconv.FormatUint(s.client.Revision(), 10))
	writer.WriteHeader(http.StatusNoContent)
}

// writeClientError maps service errors to the stable codes of CLIENT_API;
// the front ends read only `code`.
func (s *Server) writeClientError(writer http.ResponseWriter, request *http.Request, err error) {
	writer.Header().Set("X-HX-Revision", strconv.FormatUint(s.client.Revision(), 10))
	var compileErr *clientprofile.CompileError
	var fetchErr *clientprofile.FetchError
	var referenced *clientprofile.GroupReferencedError
	switch {
	case errors.As(err, &referenced):
		// the references are data the confirm dialog lists, not a message to parse
		writeJSON(writer, http.StatusConflict, map[string]any{"error": map[string]any{
			"code": "group_referenced", "message": referenced.Error(), "request_id": requestID(request),
			"group": referenced.Group, "references": referenced.References, "total": referenced.Total,
		}})
	case errors.Is(err, clientprofile.ErrRevisionConflict):
		s.writeAPIError(writer, request, http.StatusConflict, "revision_conflict", "state changed; reload and retry")
	case errors.Is(err, clientprofile.ErrNotFound):
		s.writeAPIError(writer, request, http.StatusNotFound, "not_found", "resource not found")
	case errors.Is(err, clientprofile.ErrProfileActive):
		s.writeAPIError(writer, request, http.StatusConflict, "profile_active", "the active profile cannot be deleted")
	case errors.Is(err, clientprofile.ErrProbeBusy):
		s.writeAPIError(writer, request, http.StatusConflict, "probe_busy", "another latency or speed test is running")
	case errors.Is(err, clientprofile.ErrIPAuditBusy):
		s.writeAPIError(writer, request, http.StatusConflict, "ip_audit_busy", "another IP audit is running")
	case errors.Is(err, clientprofile.ErrDiagnoseBusy):
		s.writeAPIError(writer, request, http.StatusConflict, "diagnose_busy", "another diagnosis is running")
	case errors.Is(err, clientprofile.ErrLeakCheckBusy):
		s.writeAPIError(writer, request, http.StatusConflict, "leak_check_busy", "another leak check is running")
	case errors.Is(err, clientprofile.ErrConfirmRequired):
		s.writeAPIError(writer, request, http.StatusConflict, "confirmation_required",
			"switching to the desktop proxy takes over what status.role.takeover lists; send confirm: true")
	case errors.Is(err, clientprofile.ErrServiceRole):
		s.writeAPIError(writer, request, http.StatusConflict, "service_role", err.Error())
	case errors.Is(err, clientprofile.ErrTUNUnavailable):
		s.writeAPIError(writer, request, http.StatusConflict, "tun_unavailable", err.Error())
	case errors.As(err, &compileErr):
		s.writeAPIError(writer, request, http.StatusUnprocessableEntity, compileErr.Code, compileErr.Err.Error())
	case errors.As(err, &fetchErr):
		s.writeAPIError(writer, request, http.StatusBadGateway, "fetch_failed", fetchErr.Err.Error())
	case errors.Is(err, clientprofile.ErrInvalid):
		s.writeAPIError(writer, request, http.StatusBadRequest, "invalid_request", err.Error())
	case errors.Is(err, clientprofile.ErrTooManySubscribers):
		s.writeAPIError(writer, request, http.StatusTooManyRequests, "too_many_streams", "too many open event streams")
	case errors.Is(err, clientprofile.ErrDataplaneNotReady), errors.Is(err, mihomo.ErrNotRunning):
		s.writeAPIError(writer, request, http.StatusServiceUnavailable, "dataplane_not_running", "the data plane is not running")
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		s.writeAPIError(writer, request, http.StatusRequestTimeout, "request_timeout", "request was canceled or timed out")
	default:
		s.logger.ErrorContext(request.Context(), "client API operation failed", "request_id", requestID(request), "error", err)
		s.writeAPIError(writer, request, http.StatusInternalServerError, "internal_error", "operation failed")
	}
}

// decodeClientBody decodes a JSON body strictly; a bad body is
// invalid_request in the client error shape.
func (s *Server) decodeClientBody(writer http.ResponseWriter, request *http.Request, destination any) bool {
	if err := decodeJSONBody(writer, request, destination); err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return false
	}
	return true
}

func (s *Server) clientRevision(writer http.ResponseWriter, request *http.Request) (*uint64, bool) {
	expected, err := ifMatch(request)
	if err != nil {
		s.writeClientError(writer, request, invalidRequest(err))
		return nil, false
	}
	return expected, true
}

// writeStatus answers a switch change with the new /status.
func (s *Server) writeStatus(writer http.ResponseWriter, request *http.Request) {
	status, err := s.client.Status(request.Context())
	if err != nil {
		s.writeClientError(writer, request, err)
		return
	}
	// schemaNewer: the daemon serves a newer database read-only (#51 R8).
	s.writeClientJSON(writer, http.StatusOK, struct {
		clientprofile.Status
		SchemaNewer bool `json:"schemaNewer"`
	}{status, s.systemInfo != nil && s.systemInfo.SchemaNewer})
}

func encodeEvent(name string, value any) ([]byte, error) {
	payload, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return []byte("event: " + name + "\ndata: " + string(payload) + "\n\n"), nil
}

func invalidRequest(err error) error { return fmt.Errorf("%w: %v", clientprofile.ErrInvalid, err) }
