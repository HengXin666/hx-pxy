package remote

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// TestMain doubles as a fake `ssh`: with HX_REMOTE_FAKE_SSH set, the test
// binary reads the -L spec and relays connections like OpenSSH would, or
// fails like an ssh that cannot authenticate when the host is "deny".
func TestMain(m *testing.M) {
	if os.Getenv("HX_REMOTE_FAKE_SSH") == "1" {
		os.Exit(fakeSSH(os.Args[1:]))
	}
	os.Exit(m.Run())
}

func fakeSSH(arguments []string) int {
	var forward, host string
	for index := 0; index < len(arguments); index++ {
		switch arguments[index] {
		case "-L":
			forward = arguments[index+1]
		case "--":
			host = arguments[index+1]
		}
	}
	if host == "deny" {
		fmt.Fprintln(os.Stderr, "deny: Permission denied (publickey).")
		return 255
	}
	parts := strings.Split(forward, ":")
	listener, err := net.Listen("tcp", parts[0]+":"+parts[1])
	if err != nil {
		return 255
	}
	for {
		connection, err := listener.Accept()
		if err != nil {
			return 0
		}
		go func() {
			defer connection.Close()
			upstream, err := net.Dial("tcp", parts[2]+":"+parts[3])
			if err != nil {
				return
			}
			defer upstream.Close()
			go func() { _, _ = io.Copy(upstream, connection) }()
			_, _ = io.Copy(connection, upstream)
		}()
	}
}

type fixture struct {
	service *Service
	logs    *bytes.Buffer
}

func newFixture(t *testing.T, options ...Option) fixture {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "hx.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	service, err := NewService(database, box, slog.New(slog.NewTextHandler(logs, nil)), options...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(service.Close)
	return fixture{service: service, logs: logs}
}

func stringPointer(value string) *string { return &value }

// fakeRemote answers like a remote hx-pxyd that requires key on every route
// but system/info, as a remote's loopback does.
func fakeRemote(t *testing.T, key string, features string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		if request.URL.Path == "/api/v1/system/info" {
			fmt.Fprintf(writer, `{"version":"1.9.0","profile":"server"%s}`, features)
			return
		}
		if request.Header.Get("Authorization") != "Bearer "+key {
			writer.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(writer, `{"error":{"code":"unauthenticated"}}`)
			return
		}
		switch request.URL.Path {
		case "/api/v1/dataplane/status":
			fmt.Fprint(writer, `{"state":"running","running":true,"version":"v1.19.0"}`)
		case "/api/v1/backups":
			fmt.Fprint(writer, `{"items":[]}`)
		case "/api/v1/traffic":
			fmt.Fprint(writer, `{"items":[{"upload_bytes":10,"download_bytes":100},{"upload_bytes":5,"download_bytes":50}]}`)
		default:
			http.NotFound(writer, request)
		}
	}))
}

func TestInputValidation(t *testing.T) {
	cases := []struct {
		name  string
		input Input
		ok    bool
	}{
		{"https", Input{Name: "a", Transport: TransportHTTPS, URL: "https://pxy.example.com/"}, true},
		{"loopback http", Input{Name: "a", Transport: TransportHTTPS, URL: "http://127.0.0.1:19090"}, true},
		{"public http", Input{Name: "a", Transport: TransportHTTPS, URL: "http://pxy.example.com"}, false},
		{"credentials in url", Input{Name: "a", Transport: TransportHTTPS, URL: "https://u:p@pxy.example.com"}, false},
		{"no name", Input{Transport: TransportHTTPS, URL: "https://x"}, false},
		{"unknown transport", Input{Name: "a", Transport: "ftp"}, false},
		{"ssh", Input{Name: "a", Transport: TransportSSH, SSH: &SSHTarget{Host: "tokyo"}}, true},
		{"ssh option host", Input{Name: "a", Transport: TransportSSH, SSH: &SSHTarget{Host: "-oProxyCommand=x"}}, false},
		{"ssh option user", Input{Name: "a", Transport: TransportSSH, SSH: &SSHTarget{Host: "h", User: "-x"}}, false},
		{"ssh relative identity", Input{Name: "a", Transport: TransportSSH, SSH: &SSHTarget{Host: "h", IdentityFile: "id"}}, false},
		{"ssh space host", Input{Name: "a", Transport: TransportSSH, SSH: &SSHTarget{Host: "a b"}}, false},
		{"key with space", Input{Name: "a", Transport: TransportHTTPS, URL: "https://x", APIKey: stringPointer("a b")}, false},
	}
	for _, testCase := range cases {
		_, err := testCase.input.normalize()
		if (err == nil) != testCase.ok {
			t.Errorf("%s: err = %v, want ok=%v", testCase.name, err, testCase.ok)
		}
	}
	normalized, _ := Input{Name: " a ", Transport: TransportSSH, SSH: &SSHTarget{Host: "h"}}.normalize()
	if normalized.SSH.RemotePort != DefaultRemotePort || normalized.Name != "a" {
		t.Fatalf("defaults not applied: %+v", normalized.SSH)
	}
}

func TestSSHArgumentsEndOptionsBeforeHost(t *testing.T) {
	got := strings.Join(sshArguments(SSHTarget{Host: "tokyo", Port: 2222, User: "hx", IdentityFile: "~/.ssh/id", RemotePort: 19090}, 40000), " ")
	want := "-N -T -o BatchMode=yes -o ExitOnForwardFailure=yes -o ConnectTimeout=10 -o ServerAliveInterval=15 " +
		"-o ServerAliveCountMax=3 -L 127.0.0.1:40000:127.0.0.1:19090 -p 2222 -l hx -i ~/.ssh/id -- tokyo"
	if got != want {
		t.Fatalf("args = %q", got)
	}
}

func TestMaskKey(t *testing.T) {
	for key, want := range map[string]string{"": "", "hxk_abcdefghijklmnop": "hxk_****mnop", "short": "****"} {
		if got := MaskKey(key); got != want {
			t.Errorf("MaskKey(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestRegistryKeepsKeySealedAndMasked(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	const key = "hxk_secretsecretsecret1234"
	created, err := f.service.Create(ctx, Input{Name: "tokyo", Transport: TransportHTTPS, URL: "https://pxy.example.com", APIKey: stringPointer(key)})
	if err != nil {
		t.Fatal(err)
	}
	if created.APIKeyMasked != "hxk_****1234" {
		t.Fatalf("masked = %q", created.APIKeyMasked)
	}
	if _, err := f.service.Create(ctx, Input{Name: "tokyo", Transport: TransportHTTPS, URL: "https://b.example.com"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate name err = %v", err)
	}
	// PUT without api_key keeps it; "" clears it.
	updated, err := f.service.Update(ctx, created.ID, Input{Name: "tokyo2", Transport: TransportHTTPS, URL: "https://pxy.example.com"})
	if err != nil || updated.APIKeyMasked != "hxk_****1234" || updated.Name != "tokyo2" {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	endpoint, release, err := f.service.Dial(ctx, created.ID)
	if err != nil || endpoint.APIKey != key {
		t.Fatalf("dial = %+v, %v", endpoint.Base, err)
	}
	release()
	cleared, _ := f.service.Update(ctx, created.ID, Input{Name: "tokyo2", Transport: TransportHTTPS, URL: "https://pxy.example.com", APIKey: stringPointer("")})
	if cleared.APIKeyMasked != "" {
		t.Fatalf("cleared mask = %q", cleared.APIKeyMasked)
	}
	if err := f.service.Delete(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Get(ctx, created.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete = %v", err)
	}
	if strings.Contains(f.logs.String(), key) {
		t.Fatal("api key reached the log")
	}
}

func TestTestReportsVersionTrafficAndCodes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	const key = "hxk_goodgoodgoodgood"
	good := fakeRemote(t, key, `,"features":["dataplane","traffic","nodes"]`)
	defer good.Close()
	remote, _ := f.service.Create(ctx, Input{Name: "good", Transport: TransportHTTPS, URL: good.URL, APIKey: stringPointer(key)})
	result, err := f.service.Test(ctx, remote.ID)
	if err != nil || !result.OK || result.Version != "1.9.0" || result.DataPlane == nil || !result.DataPlane.Running ||
		result.Today == nil || result.Today.DownloadBytes != 150 || result.Today.UploadBytes != 15 {
		t.Fatalf("test = %+v, %v", result, err)
	}
	listed, _ := f.service.Get(ctx, remote.ID)
	if listed.LastTest == nil || !listed.LastTest.OK {
		t.Fatalf("last test not kept: %+v", listed.LastTest)
	}

	bad, _ := f.service.Create(ctx, Input{Name: "bad", Transport: TransportHTTPS, URL: good.URL, APIKey: stringPointer("hxk_wrongwrongwrong")})
	if result, _ := f.service.Test(ctx, bad.ID); result.OK || result.Code != CodeUnauthorized {
		t.Fatalf("bad key = %+v", result)
	}

	old := fakeRemote(t, key, "")
	defer old.Close()
	skew, _ := f.service.Create(ctx, Input{Name: "old", Transport: TransportHTTPS, URL: old.URL, APIKey: stringPointer(key)})
	if result, _ := f.service.Test(ctx, skew.ID); result.Code != CodeVersionSkew {
		t.Fatalf("old remote = %+v", result)
	}

	closed := httptest.NewServer(http.NotFoundHandler())
	closedURL := closed.URL
	closed.Close()
	gone, _ := f.service.Create(ctx, Input{Name: "gone", Transport: TransportHTTPS, URL: closedURL})
	if result, _ := f.service.Test(ctx, gone.ID); result.Code != CodeUnreachable {
		t.Fatalf("closed remote = %+v", result)
	}

	tlsRemote := httptest.NewTLSServer(http.NotFoundHandler())
	defer tlsRemote.Close()
	untrusted, _ := f.service.Create(ctx, Input{Name: "tls", Transport: TransportHTTPS, URL: tlsRemote.URL})
	if result, _ := f.service.Test(ctx, untrusted.ID); result.Code != CodeTLSError {
		t.Fatalf("untrusted certificate = %+v", result)
	}
	if _, err := f.service.Test(ctx, "remote-missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing remote err = %v", err)
	}
	if strings.Contains(f.logs.String(), key) {
		t.Fatal("api key reached the log")
	}
}

func remotePort(t *testing.T, server *httptest.Server) int {
	t.Helper()
	return server.Listener.Addr().(*net.TCPAddr).Port
}

func TestSSHTunnelIsSharedIdlesOutAndDies(t *testing.T) {
	t.Setenv("HX_REMOTE_FAKE_SSH", "1")
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, WithSSHCommand(executable), WithIdleTimeout(300*time.Millisecond))
	ctx := context.Background()
	const key = "hxk_tunneltunneltunnel"
	upstream := fakeRemote(t, key, `,"features":["nodes"]`)
	defer upstream.Close()
	remote, err := f.service.Create(ctx, Input{Name: "ssh", Transport: TransportSSH,
		SSH: &SSHTarget{Host: "tokyo", RemotePort: remotePort(t, upstream)}, APIKey: stringPointer(key)})
	if err != nil {
		t.Fatal(err)
	}
	first, releaseFirst, err := f.service.Dial(ctx, remote.ID)
	if err != nil {
		t.Fatal(err)
	}
	second, releaseSecond, err := f.service.Dial(ctx, remote.ID)
	if err != nil || first.Base.Host != second.Base.Host {
		t.Fatalf("second dial = %v, %v (want the same tunnel %v)", second.Base, err, first.Base)
	}
	if count := f.service.tunnels.count(); count != 1 {
		t.Fatalf("tunnels = %d", count)
	}
	response, err := http.Get(first.Base.String() + "/api/v1/system/info")
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	releaseFirst()
	releaseSecond()
	if result, _ := f.service.Test(ctx, remote.ID); !result.OK {
		t.Fatalf("test through tunnel = %+v", result)
	}
	deadline := time.Now().Add(5 * time.Second)
	for f.service.tunnels.count() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("idle tunnel was not closed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	// Kill is asynchronous; the port closes once the process is gone.
	for {
		connection, err := net.DialTimeout("tcp", first.Base.Host, 200*time.Millisecond)
		if err != nil {
			break
		}
		_ = connection.Close()
		if time.Now().After(deadline) {
			t.Fatal("tunnel port still accepts after idle close")
		}
		time.Sleep(50 * time.Millisecond)
	}

	// A live tunnel dies with Close (daemon exit).
	live, releaseLive, err := f.service.Dial(ctx, remote.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer releaseLive()
	f.service.Close()
	if _, err := net.DialTimeout("tcp", live.Base.Host, 200*time.Millisecond); err == nil {
		t.Fatal("tunnel port still accepts after Close")
	}
}

func TestSSHFailureIsUnreachableWithStderr(t *testing.T) {
	t.Setenv("HX_REMOTE_FAKE_SSH", "1")
	executable, _ := os.Executable()
	f := newFixture(t, WithSSHCommand(executable))
	ctx := context.Background()
	remote, _ := f.service.Create(ctx, Input{Name: "deny", Transport: TransportSSH, SSH: &SSHTarget{Host: "deny"}})
	result, err := f.service.Test(ctx, remote.ID)
	if err != nil || result.Code != CodeUnreachable || !strings.Contains(result.Message, "Permission denied") {
		t.Fatalf("result = %+v, %v", result, err)
	}
	if f.service.tunnels.count() != 0 {
		t.Fatal("failed tunnel left in the registry")
	}
}
