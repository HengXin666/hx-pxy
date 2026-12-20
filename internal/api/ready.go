package api

import (
	"errors"
	"net/http"
)

/*
R13: /health/ready 也看数据面
docs/RELIABILITY.md R13
*/

// ReadyReasonDataplaneNotRunning is the /health/ready reason when the data
// plane has a document to serve but is not running (CLIENT_API §1).
const ReadyReasonDataplaneNotRunning = "dataplane_not_running"

// DataplaneReadiness reports the data plane for /health/ready: serving is
// whether it has something to serve (a non-idle desired state), running
// whether it runs.
type DataplaneReadiness func() (serving, running bool)

// WithDataplaneReadiness makes /health/ready answer 503 with reason
// dataplane_not_running while the data plane should serve but does not.
func WithDataplaneReadiness(check DataplaneReadiness) Option {
	return func(server *Server) error {
		if check == nil {
			return errors.New("dataplane readiness check is required")
		}
		server.dataplaneReady = check
		return nil
	}
}

func (s *Server) SetReady(ready bool) {
	s.ready.Store(ready)
}

func (s *Server) handleReady(writer http.ResponseWriter, request *http.Request) {
	if request.Method != http.MethodGet {
		methodNotAllowed(writer, request, http.MethodGet)
		return
	}
	if !s.ready.Load() {
		writeJSON(writer, http.StatusServiceUnavailable, map[string]string{"status": "not_ready"})
		return
	}
	if s.dataplaneReady != nil {
		if serving, running := s.dataplaneReady(); serving && !running {
			writeJSON(writer, http.StatusServiceUnavailable,
				map[string]string{"status": "not_ready", "reason": ReadyReasonDataplaneNotRunning})
			return
		}
	}
	writeJSON(writer, http.StatusOK, map[string]string{"status": "ready"})
}
