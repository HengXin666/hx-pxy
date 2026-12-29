package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/envrepair"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

type stubEnvRepair struct {
	applied []string
	undoErr error
}

func (s *stubEnvRepair) Plan(context.Context) (envrepair.Plan, error) {
	return envrepair.Plan{Actions: []envrepair.Action{{ID: "ip_rule:inet:9100:ab", Kind: envrepair.KindIPRule,
		Privilege: envrepair.PrivilegeNetAdmin, Undoable: true}}}, nil
}

func (s *stubEnvRepair) Apply(_ context.Context, ids []string) (envrepair.ApplyResult, error) {
	s.applied = ids
	return envrepair.ApplyResult{BackupID: "b1", Results: []envrepair.Result{{ID: ids[0], Status: envrepair.StatusDone}}}, nil
}

func (s *stubEnvRepair) Backups() ([]envrepair.Backup, error) {
	return []envrepair.Backup{{ID: "b1"}}, nil
}

func (s *stubEnvRepair) Undo(_ context.Context, id string) (envrepair.Backup, error) {
	if id != "b1" {
		return envrepair.Backup{}, envrepair.ErrNotFound
	}
	return envrepair.Backup{ID: id}, s.undoErr
}

func newEnvRepairTestServer(t *testing.T, repair EnvRepairService) http.Handler {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "client.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	client, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(&clientDataplane{}))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithClient(client, testClientToken), WithEnvRepair(repair))
	if err != nil {
		t.Fatal(err)
	}
	return server.Handler()
}

func TestClientEnvRepair(t *testing.T) {
	repair := &stubEnvRepair{}
	handler := newEnvRepairTestServer(t, repair)

	plan := clientRequest(t, handler, http.MethodGet, "/api/v1/client/envfix", "", nil)
	var preview envrepair.Plan
	if plan.Code != http.StatusOK || json.Unmarshal(plan.Body.Bytes(), &preview) != nil || len(preview.Actions) != 1 ||
		preview.Actions[0].Privilege != envrepair.PrivilegeNetAdmin {
		t.Fatalf("plan: %d %s", plan.Code, plan.Body)
	}
	empty := clientRequest(t, handler, http.MethodPost, "/api/v1/client/envfix/apply", `{"ids":[]}`, nil)
	if empty.Code != http.StatusBadRequest || clientErrorCode(t, empty) != "invalid_request" || repair.applied != nil {
		t.Fatalf("apply without ids: %d %s", empty.Code, empty.Body)
	}
	applied := clientRequest(t, handler, http.MethodPost, "/api/v1/client/envfix/apply", `{"ids":["ip_rule:inet:9100:ab"]}`, nil)
	if applied.Code != http.StatusOK || !slices.Equal(repair.applied, []string{"ip_rule:inet:9100:ab"}) {
		t.Fatalf("apply: %d %s", applied.Code, applied.Body)
	}
	backups := clientRequest(t, handler, http.MethodGet, "/api/v1/client/envfix/backups", "", nil)
	if backups.Code != http.StatusOK {
		t.Fatalf("backups: %d %s", backups.Code, backups.Body)
	}
	missing := clientRequest(t, handler, http.MethodPost, "/api/v1/client/envfix/backups/nope/undo", "", nil)
	if missing.Code != http.StatusNotFound || clientErrorCode(t, missing) != "not_found" {
		t.Fatalf("undo unknown: %d %s", missing.Code, missing.Body)
	}
	if undone := clientRequest(t, handler, http.MethodPost, "/api/v1/client/envfix/backups/b1/undo", "", nil); undone.Code != http.StatusOK {
		t.Fatalf("undo: %d %s", undone.Code, undone.Body)
	}
	repair.undoErr = errors.New("ip_rule:inet:9100:ab: permission denied")
	partial := clientRequest(t, handler, http.MethodPost, "/api/v1/client/envfix/backups/b1/undo", "", nil)
	if partial.Code != http.StatusConflict || clientErrorCode(t, partial) != "undo_incomplete" {
		t.Fatalf("undo incomplete: %d %s", partial.Code, partial.Body)
	}
}

func TestClientEnvRepairNeedsToken(t *testing.T) {
	handler := newEnvRepairTestServer(t, &stubEnvRepair{})
	recorder := clientRequest(t, handler, http.MethodGet, "/api/v1/client/envfix", "", map[string]string{"Authorization": ""})
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d %s", recorder.Code, recorder.Body)
	}
}
