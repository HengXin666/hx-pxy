package main

import (
	"fmt"
	"net"
	"os"
	"strings"
)

// notifySocketEnv is the systemd notification socket variable (sd_notify(3)).
const notifySocketEnv = "NOTIFY_SOCKET"

// takeNotifySocket reads NOTIFY_SOCKET and removes it from the environment, so
// child processes (Mihomo, ssh, the terminal shell) never inherit it. Empty
// when not run by a Type=notify unit.
func takeNotifySocket() string {
	socket := os.Getenv(notifySocketEnv)
	_ = os.Unsetenv(notifySocketEnv)
	return socket
}

// sdNotify sends one sd_notify state datagram, such as "READY=1", without
// libsystemd. An empty socket is a no-op. A leading '@' names an abstract
// socket. Only unix datagram sockets are supported (the user and system
// managers use them).
func sdNotify(socket, state string) error {
	if socket == "" {
		return nil
	}
	if !strings.HasPrefix(socket, "/") && !strings.HasPrefix(socket, "@") {
		return fmt.Errorf("unsupported %s %q", notifySocketEnv, socket)
	}
	name := socket
	if strings.HasPrefix(name, "@") {
		name = "\x00" + name[1:]
	}
	connection, err := net.DialUnix("unixgram", nil, &net.UnixAddr{Name: name, Net: "unixgram"})
	if err != nil {
		return fmt.Errorf("dial %s: %w", notifySocketEnv, err)
	}
	defer connection.Close()
	if _, err := connection.Write([]byte(state)); err != nil {
		return fmt.Errorf("write %s: %w", notifySocketEnv, err)
	}
	return nil
}
