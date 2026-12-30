package mihomo

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// waitForwarding waits until the mixed listener on port carries a CONNECT
// tunnel end to end. A Mihomo process opens its listeners before its tunnel
// runs (hub/executor ApplyConfig calls tunnel.OnRunning last), and until then
// it answers CONNECT with 200 and closes the connection. Call it after a test
// starts a new Mihomo process and before it asserts on traffic; a hot reload
// needs no wait, since PUT /configs returns once the tunnel runs again.
func waitForwarding(t *testing.T, port int, user, password string) {
	t.Helper()
	echo := startEchoServer(t)
	address := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(5 * time.Second)
	var err error
	for time.Now().Before(deadline) {
		if err = probeTunnel(address, echo, user, password); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("Mihomo on %s did not start forwarding: %v", address, err)
}

func probeTunnel(address, target, user, password string) error {
	conn, err := net.DialTimeout("tcp", address, time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	authorization := ""
	if user != "" {
		authorization = "Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password)) + "\r\n"
	}
	fmt.Fprintf(conn, "CONNECT %s HTTP/1.1\r\nHost: %s\r\n%s\r\n", target, target, authorization)
	reader := bufio.NewReader(conn)
	status, err := reader.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.Contains(status, " 200") {
		return fmt.Errorf("CONNECT answer %q", status)
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		if line == "\r\n" {
			break
		}
	}
	if _, err := io.WriteString(conn, "probe\n"); err != nil {
		return err
	}
	if got, err := reader.ReadString('\n'); err != nil || got != "probe\n" {
		return fmt.Errorf("probe echoed %q: %v", got, err)
	}
	return nil
}
