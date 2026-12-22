package api

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/portforward"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// newForwardsTestServer wires a real port forward service whose supervisor
// never runs: the API contract does not depend on ssh.
func newForwardsTestServer(t *testing.T) (*Server, *clientprofile.Service) {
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
	forwards, err := portforward.NewService(database, portforward.WithSSHCommand("false"))
	if err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)),
		WithClient(client, testClientToken), WithForwards(forwards, client))
	if err != nil {
		t.Fatal(err)
	}
	return server, client
}

func TestClientForwardsCRUD(t *testing.T) {
	server, client := newForwardsTestServer(t)
	handler := server.Handler()
	const body = `{"name":"开发机 8787","target":"loli@192.0.2.10","localPort":18787,"remotePort":8787}`

	created := clientRequest(t, handler, http.MethodPost, "/api/v1/client/forwards", body, map[string]string{"If-Match": "0"})
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	var view portforward.View
	if err := json.Unmarshal(created.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.ID == "" || view.LocalAddress != "127.0.0.1:18787" || view.RemoteHost != "127.0.0.1" || !view.Enabled ||
		view.Status.State != portforward.StateStarting {
		t.Fatalf("created view = %+v", view)
	}
	if client.Revision() != 1 || created.Header().Get("X-HX-Revision") != "1" {
		t.Fatalf("revision after create = %d, header %q", client.Revision(), created.Header().Get("X-HX-Revision"))
	}

	stale := clientRequest(t, handler, http.MethodPost, "/api/v1/client/forwards",
		`{"target":"example.com","localPort":18788,"remotePort":1}`, map[string]string{"If-Match": "0"})
	if stale.Code != http.StatusConflict || clientErrorCode(t, stale) != "revision_conflict" {
		t.Fatalf("stale If-Match: %d %s", stale.Code, stale.Body)
	}
	taken := clientRequest(t, handler, http.MethodPost, "/api/v1/client/forwards", body, nil)
	if taken.Code != http.StatusConflict || clientErrorCode(t, taken) != "forward_port_taken" {
		t.Fatalf("same local port: %d %s", taken.Code, taken.Body)
	}
	invalid := clientRequest(t, handler, http.MethodPost, "/api/v1/client/forwards",
		`{"target":"example.com","localHost":"0.0.0.0","localPort":1,"remotePort":1}`, nil)
	if invalid.Code != http.StatusBadRequest || clientErrorCode(t, invalid) != "invalid_request" {
		t.Fatalf("public bind: %d %s", invalid.Code, invalid.Body)
	}
	if client.Revision() != 1 {
		t.Fatalf("failed writes moved the revision to %d", client.Revision())
	}

	list := clientRequest(t, handler, http.MethodGet, "/api/v1/client/forwards", "", nil)
	var listed struct {
		Forwards []portforward.View `json:"forwards"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil || len(listed.Forwards) != 1 {
		t.Fatalf("list: %s %v", list.Body, err)
	}

	path := "/api/v1/client/forwards/" + view.ID
	updated := clientRequest(t, handler, http.MethodPut, path,
		`{"name":"dev","target":"loli@192.0.2.10","localPort":18787,"remotePort":8787,"enabled":false}`, map[string]string{"If-Match": "1"})
	if updated.Code != http.StatusOK || !strings.Contains(updated.Body.String(), `"state":"stopped"`) {
		t.Fatalf("disable: %d %s", updated.Code, updated.Body)
	}
	restart := clientRequest(t, handler, http.MethodPost, path+"/restart", "", nil)
	if restart.Code != http.StatusBadRequest {
		t.Fatalf("restart disabled: %d %s", restart.Code, restart.Body)
	}
	release := clientRequest(t, handler, http.MethodPost, path+"/release-systemd", "", nil)
	if release.Code != http.StatusBadRequest {
		t.Fatalf("release a forward that was not adopted: %d %s", release.Code, release.Body)
	}
	deleted := clientRequest(t, handler, http.MethodDelete, path, "", map[string]string{"If-Match": "2"})
	if deleted.Code != http.StatusNoContent || client.Revision() != 3 {
		t.Fatalf("delete: %d revision %d", deleted.Code, client.Revision())
	}
	missing := clientRequest(t, handler, http.MethodPut, path, `{"target":"example.com","localPort":1,"remotePort":1}`, nil)
	if missing.Code != http.StatusNotFound || clientErrorCode(t, missing) != "not_found" {
		t.Fatalf("update deleted: %d %s", missing.Code, missing.Body)
	}
}

func TestClientForwardsImportWithoutUnits(t *testing.T) {
	server, _ := newForwardsTestServer(t)
	handler := server.Handler()
	scan := clientRequest(t, handler, http.MethodPost, "/api/v1/client/forwards/import-systemd", "", nil)
	if scan.Code != http.StatusOK || strings.TrimSpace(scan.Body.String()) != `{"actionable":0,"candidates":[]}` {
		t.Fatalf("scan: %d %s", scan.Code, scan.Body)
	}
	adopt := clientRequest(t, handler, http.MethodPost, "/api/v1/client/forwards/adopt-systemd", `{"units":["a.service"]}`, nil)
	if adopt.Code != http.StatusBadRequest {
		t.Fatalf("adopt without units: %d %s", adopt.Code, adopt.Body)
	}
	stale := clientRequest(t, handler, http.MethodPost, "/api/v1/client/forwards/adopt-systemd", `{"units":["a.service"]}`,
		map[string]string{"If-Match": "9"})
	if stale.Code != http.StatusConflict || clientErrorCode(t, stale) != "revision_conflict" {
		t.Fatalf("adopt with stale If-Match: %d %s", stale.Code, stale.Body)
	}
}

func TestClientForwardsEventTopic(t *testing.T) {
	server, _ := newForwardsTestServer(t)
	testServer := httptest.NewServer(server.Handler())
	defer testServer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	request, _ := http.NewRequestWithContext(ctx, http.MethodGet, testServer.URL+"/api/v1/client/events?topics=forwards", nil)
	request.Header.Set("Authorization", "Bearer "+testClientToken)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	if name, _ := readRawEvent(t, reader); name != "state" {
		t.Fatalf("first event = %q", name)
	}
	if name, data := readRawEvent(t, reader); name != "forwards" || data != `{"forwards":[]}` {
		t.Fatalf("second event = %q %s", name, data)
	}
	created := clientRequest(t, server.Handler(), http.MethodPost, "/api/v1/client/forwards",
		`{"target":"example.com","localPort":18790,"remotePort":80}`, nil)
	if created.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", created.Code, created.Body)
	}
	for {
		name, data := readRawEvent(t, reader)
		if name == "forwards" && strings.Contains(data, `"localPort":18790`) {
			break
		}
	}
	cancel()
}

func readRawEvent(t *testing.T, reader *bufio.Reader) (string, string) {
	t.Helper()
	var name, data string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("read event: %v", err)
		}
		line = strings.TrimRight(line, "\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "" && name != "":
			return name, data
		}
	}
}
