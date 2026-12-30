package testport

import (
	"net"
	"strconv"
	"testing"
)

func TestReserveHandsOutDistinctBindablePortsBelowTheEphemeralRange(t *testing.T) {
	seen := map[int]bool{}
	for range 50 {
		port := Reserve(t)
		if port < lowest || port >= ephemeralStart() {
			t.Fatalf("port %d is outside [%d, %d)", port, lowest, ephemeralStart())
		}
		if seen[port] {
			t.Fatalf("port %d handed out twice", port)
		}
		seen[port] = true
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatalf("reserved port %d is not bindable: %v", port, err)
		}
		_ = listener.Close()
	}
}
