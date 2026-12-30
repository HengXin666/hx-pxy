// Package testport hands a test a loopback TCP port for a process the test
// starts later, such as Mihomo.
//
// Listening on :0 and closing the listener is not a reservation: the port
// comes from the kernel's ephemeral range, so the source port of any outgoing
// connection, or the next :0 listener, can take it before the process binds,
// and the Manager then withholds the listener as held by another process. A
// port below that range is never handed out on its own, so it stays free
// unless something binds it by number.
package testport

import (
	"math/rand/v2"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

const lowest = 10000

var (
	mu     sync.Mutex
	handed = map[int]bool{}
)

// Reserve returns a free loopback port below the ephemeral range that no
// other Reserve call in this test binary returned.
func Reserve(t testing.TB) int {
	t.Helper()
	highest := ephemeralStart() - 1
	mu.Lock()
	defer mu.Unlock()
	for range 200 {
		port := lowest + rand.IntN(highest-lowest+1)
		if handed[port] {
			continue
		}
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			continue
		}
		_ = listener.Close()
		handed[port] = true
		return port
	}
	t.Fatalf("no free loopback port between %d and %d", lowest, highest)
	return 0
}

// ephemeralStart is the first port of the kernel's ephemeral range; 32768 is
// the Linux default and below the IANA range other systems use.
func ephemeralStart() int {
	content, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range")
	if err != nil {
		return 32768
	}
	fields := strings.Fields(string(content))
	if len(fields) == 0 {
		return 32768
	}
	start, err := strconv.Atoi(fields[0])
	if err != nil || start <= lowest+1000 {
		return 32768
	}
	return start
}
