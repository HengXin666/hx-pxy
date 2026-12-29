package entry

import (
	"context"
	"net"
	"runtime"
	"testing"
)

// While another TUN owns the default route, or in the client's service
// role, the unified entry dials by the default route instead of binding the
// egress interface (here one that does not exist, so a bound dial fails).
func TestEgressPinnedDecidesPerDial(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("interface binding is Linux only")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	pinned := false
	router := NewRouter(&snapshotHolder{}, nil)
	router.SetEgressInterface("hx-no-such-if", func() bool { return pinned })
	conn, err := router.egress(context.Background(), "tcp", listener.Addr().String())
	if err != nil {
		t.Fatalf("unpinned dial = %v", err)
	}
	conn.Close()
	pinned = true
	if conn, err := router.egress(context.Background(), "tcp", listener.Addr().String()); err == nil {
		conn.Close()
		t.Fatal("pinned dial to a missing interface succeeded")
	}
}
