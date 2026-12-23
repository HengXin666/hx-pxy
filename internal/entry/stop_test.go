package entry

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

// streamServer reads one line, then sends size bytes and keeps the
// connection open, like a long download the daemon stops in the middle of.
func streamServer(t *testing.T, size int) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				line := make([]byte, 3)
				if _, err := io.ReadFull(conn, line); err != nil {
					return
				}
				_, _ = conn.Write([]byte(strings.Repeat("x", size)))
				_, _ = io.Copy(io.Discard, conn) // hold until the relay closes
			}()
		}
	}()
	return listener.Addr().String()
}

// #108 1.4: bytes relayed before the daemon stops all reach the store before
// Wait returns, i.e. before main closes the database. The relay is still
// open at the stop and its last chunk (below usageChunk) was never booked.
func TestEntryStopPersistsEveryRelayedByte(t *testing.T) {
	memory := newMemoryStore()
	service, err := NewService(context.Background(), Config{Listen: "127.0.0.1:0"}, memory, plainCipher{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	service.router.allowLocal = true
	tenant, err := service.Tenants().Create(context.Background(), TenantRequest{Name: "acme", Pools: []string{"direct"}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	service.Start(ctx)
	service.mutex.Lock()
	address := service.boundAddress
	service.mutex.Unlock()

	const download = 100 << 10 // below usageChunk: only the stop books it
	conn, err := net.DialTimeout("tcp", address, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := socksClientConnect(conn, "acme-pool-direct", tenant.Secret, streamServer(t, download)); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, "go\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, make([]byte, download)); err != nil {
		t.Fatalf("read the download: %v", err)
	}

	started := time.Now()
	cancel()
	if !service.Wait(10 * time.Second) {
		t.Fatal("entry did not stop")
	}
	if took := time.Since(started); took > 2*time.Second {
		t.Fatalf("stop took %s with one relay open", took)
	}
	items, _ := memory.ListEntryTenants(context.Background())
	if len(items) != 1 || items[0].TotalBytes != download+3 {
		t.Fatalf("persisted usage = %+v, want %d bytes", items, download+3)
	}
}

// Wait on a service that never started returns at once.
func TestEntryWaitWithoutStart(t *testing.T) {
	service, err := NewService(context.Background(), Config{}, newMemoryStore(), plainCipher{}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !service.Wait(time.Millisecond) {
		t.Fatal("Wait without Start blocked")
	}
}
