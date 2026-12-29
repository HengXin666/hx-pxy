package resolved

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBodiesMatchTheWireFormat(t *testing.T) {
	// ia(sb): ifindex 7, array len 12 (struct at 8: string "." = 4+1+1, pad to 4, bool 4)
	want := []byte{7, 0, 0, 0, 12, 0, 0, 0, 1, 0, 0, 0, '.', 0, 0, 0, 1, 0, 0, 0}
	if got := domainsBody(7); !bytes.Equal(got, want) {
		t.Fatalf("domains body\n got %v\nwant %v", got, want)
	}
	// ia(iay): ifindex 7, array len 12 (struct at 8: family 2, ay len 4, 198.18.0.2)
	want = []byte{7, 0, 0, 0, 12, 0, 0, 0, 2, 0, 0, 0, 4, 0, 0, 0, 198, 18, 0, 2}
	if got := dnsBody(7, []netip.Addr{netip.MustParseAddr("198.18.0.2")}); !bytes.Equal(got, want) {
		t.Fatalf("dns body\n got %v\nwant %v", got, want)
	}
	if got := defaultRouteBody(7); !bytes.Equal(got, []byte{7, 0, 0, 0, 1, 0, 0, 0}) {
		t.Fatalf("default-route body %v", got)
	}
}

// fakeBus answers EXTERNAL auth, sends NameAcquired before the Hello reply,
// records each call and answers it, failing the members in fail.
type fakeBus struct {
	calls chan call
	fail  map[string]string
}

type call struct {
	member string
	flags  byte
	body   []byte
}

func (b *fakeBus) serve(t *testing.T, listener net.Listener) {
	conn, err := listener.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	if line, _ := reader.ReadString('\n'); !strings.HasPrefix(line, "\x00AUTH EXTERNAL ") {
		t.Errorf("auth line %q", line)
		return
	}
	_, _ = conn.Write([]byte("OK 0123456789abcdef\r\n"))
	if line, _ := reader.ReadString('\n'); line != "BEGIN\r\n" {
		t.Errorf("begin line %q", line)
		return
	}
	for {
		head := make([]byte, 16)
		if _, err := ioReadFull(reader, head); err != nil {
			return
		}
		bodyLen, serial, fieldsLen := binary.LittleEndian.Uint32(head[4:]), binary.LittleEndian.Uint32(head[8:]), binary.LittleEndian.Uint32(head[12:])
		rest := make([]byte, int((fieldsLen+7)&^7)+int(bodyLen))
		if _, err := ioReadFull(reader, rest); err != nil {
			return
		}
		member := memberOf(t, rest[:fieldsLen])
		b.calls <- call{member: member, flags: head[2], body: rest[(fieldsLen+7)&^7:]}
		if member == "Hello" {
			_, _ = conn.Write(reply(typeMethodCall+3, 0, "", "")) // a signal: no reply serial
		}
		if name, failed := b.fail[member]; failed {
			_, _ = conn.Write(reply(typeError, serial, name, "Interactive authentication required."))
			continue
		}
		_, _ = conn.Write(reply(typeMethodReturn, serial, "", ""))
	}
}

func ioReadFull(r *bufio.Reader, buf []byte) (int, error) {
	n := 0
	for n < len(buf) {
		m, err := r.Read(buf[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

func memberOf(t *testing.T, fields []byte) string {
	d := decoder{buf: fields, order: binary.LittleEndian, base: 16}
	for d.more() {
		d.align(8)
		code := d.byte()
		sig := d.signature()
		var value string
		switch sig {
		case "s", "o":
			value = d.string()
		case "g":
			value = d.signature()
		}
		if code == fieldMember {
			return value
		}
	}
	t.Error("call without a member")
	return ""
}

func reply(kind byte, serial uint32, errorName, text string) []byte {
	var fields encoder
	if serial != 0 {
		fields.align(8)
		fields.byte(fieldReplySerial)
		fields.signature("u")
		fields.u32(serial)
	}
	var body encoder
	if errorName != "" {
		fields.align(8)
		fields.byte(fieldErrorName)
		fields.signature("s")
		fields.string(errorName)
		fields.align(8)
		fields.byte(fieldSignature)
		fields.signature("g")
		fields.signature("s")
		body.string(text)
	}
	var m encoder
	m.buf = append(m.buf, 'l', kind, 0, 1)
	m.u32(uint32(len(body.buf)))
	m.u32(99)
	m.u32(uint32(len(fields.buf)))
	m.buf = append(m.buf, fields.buf...)
	m.align(8)
	return append(m.buf, body.buf...)
}

func startBus(t *testing.T, fail map[string]string) (string, *fakeBus) {
	socket := filepath.Join(t.TempDir(), "bus")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	bus := &fakeBus{calls: make(chan call, 8), fail: fail}
	go bus.serve(t, listener)
	return socket, bus
}

func TestRouteAllDNSMakesTheThreeInteractiveCalls(t *testing.T) {
	socket, bus := startBus(t, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := Dial(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := RouteAllDNS(ctx, conn, 7, []netip.Addr{netip.MustParseAddr("198.18.0.2")}); err != nil {
		t.Fatal(err)
	}
	if hello := <-bus.calls; hello.member != "Hello" || hello.flags&flagAllowInteractive != 0 {
		t.Fatalf("first call %+v", hello)
	}
	for _, member := range []string{"SetLinkDomains", "SetLinkDefaultRoute", "SetLinkDNS"} {
		got := <-bus.calls
		if got.member != member || got.flags&flagAllowInteractive == 0 {
			t.Fatalf("call %q flags %#x, want %q interactive", got.member, got.flags, member)
		}
	}
}

func TestRouteAllDNSReportsTheRefusal(t *testing.T) {
	socket, _ := startBus(t, map[string]string{"SetLinkDefaultRoute": "org.freedesktop.DBus.Error.InteractiveAuthorizationRequired"})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := Dial(ctx, socket)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	err = RouteAllDNS(ctx, conn, 7, []netip.Addr{netip.MustParseAddr("198.18.0.2")})
	var busErr *Error
	if !errors.As(err, &busErr) || !strings.HasSuffix(busErr.Name, "InteractiveAuthorizationRequired") ||
		!strings.Contains(err.Error(), "SetLinkDefaultRoute") || !strings.Contains(err.Error(), "Interactive authentication required") {
		t.Fatalf("error %v", err)
	}
}
