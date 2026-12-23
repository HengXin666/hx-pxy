package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// #108 1.3: from Listen on, callers get an answer: live 200, ready and every
// other path 503 `starting` (with Retry-After), then the full handler.
func TestManagementServerAnswersWhileStarting(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	management := startManagementServer(listener, testLogger())
	defer management.close()
	base := "http://" + listener.Addr().String()
	client := &http.Client{Timeout: 2 * time.Second}
	get := func(path string) (*http.Response, map[string]any) {
		t.Helper()
		response, err := client.Get(base + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer response.Body.Close()
		raw, _ := io.ReadAll(response.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Fatalf("GET %s body %q: %v", path, raw, err)
		}
		return response, body
	}

	if response, body := get("/health/live"); response.StatusCode != http.StatusOK || body["status"] != "live" {
		t.Fatalf("live while starting: %d %v", response.StatusCode, body)
	}
	response, body := get("/health/ready")
	if response.StatusCode != http.StatusServiceUnavailable || body["status"] != "not_ready" || body["reason"] != "starting" {
		t.Fatalf("ready while starting: %d %v", response.StatusCode, body)
	}
	response, body = get("/api/v1/system/info")
	code, _ := body["error"].(map[string]any)["code"].(string)
	if response.StatusCode != http.StatusServiceUnavailable || code != "starting" || response.Header.Get("Retry-After") != "1" {
		t.Fatalf("api while starting: %d %v Retry-After=%q", response.StatusCode, body, response.Header.Get("Retry-After"))
	}

	management.ready(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"status":"ready"}`))
	}))
	if response, body := get("/health/ready"); response.StatusCode != http.StatusOK || body["status"] != "ready" {
		t.Fatalf("ready after swap: %d %v", response.StatusCode, body)
	}
	if err := management.shutdown(time.Second); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	// A second stop (the deferred close) neither blocks nor errors.
	management.close()
}

func TestSDNotifySendsReadyToTheSocket(t *testing.T) {
	for _, abstract := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "notify.sock")
		name, socket := path, path
		if abstract {
			name = "\x00hx-pxyd-test-" + filepath.Base(filepath.Dir(path))
			socket = "@" + name[1:]
		}
		receiver, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: name, Net: "unixgram"})
		if err != nil {
			t.Fatal(err)
		}
		if err := sdNotify(socket, "READY=1"); err != nil {
			t.Fatalf("abstract=%v: %v", abstract, err)
		}
		_ = receiver.SetReadDeadline(time.Now().Add(2 * time.Second))
		buffer := make([]byte, 64)
		n, err := receiver.Read(buffer)
		receiver.Close()
		if err != nil || string(buffer[:n]) != "READY=1" {
			t.Fatalf("abstract=%v: got %q, %v", abstract, buffer[:n], err)
		}
	}
	if err := sdNotify("", "READY=1"); err != nil {
		t.Fatalf("no socket must be a no-op: %v", err)
	}
	if err := sdNotify("vsock:2:9", "READY=1"); err == nil {
		t.Fatal("unsupported socket address accepted")
	}
}

func TestTakeNotifySocketKeepsItFromChildren(t *testing.T) {
	t.Setenv(notifySocketEnv, "/run/user/1000/systemd/notify")
	if got := takeNotifySocket(); got != "/run/user/1000/systemd/notify" {
		t.Fatalf("takeNotifySocket = %q", got)
	}
	if _, set := os.LookupEnv(notifySocketEnv); set {
		t.Fatal("NOTIFY_SOCKET still in the environment")
	}
}
