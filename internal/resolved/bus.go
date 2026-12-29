// Package resolved sets the DNS of one network link in systemd-resolved over
// the system D-Bus, the three calls `resolvectl domain|default-route|dns`
// make, from the calling process itself.
//
// hx-pxy needs that so the polkit subject of the calls is hx-pxyd, the
// program the desktop's trust rule names, and not /usr/bin/resolvectl (issue
// #174). The package speaks just enough D-Bus for it: EXTERNAL auth, Hello,
// method calls whose bodies are an int32 followed by one array or bool, and
// the method return or error that answers them.
package resolved

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"time"
)

// SystemBusSocket is the system bus address on Linux.
const SystemBusSocket = "/run/dbus/system_bus_socket"

const (
	typeMethodCall   = 1
	typeMethodReturn = 2
	typeError        = 3

	// flagAllowInteractive lets the service ask polkit's agent (a card)
	// instead of refusing outright.
	flagAllowInteractive = 0x4

	fieldPath        = 1
	fieldInterface   = 2
	fieldMember      = 3
	fieldErrorName   = 4
	fieldReplySerial = 5
	fieldDestination = 6
	fieldSignature   = 8

	maxMessage = 1 << 20
)

// Error is a D-Bus error reply.
type Error struct {
	Name    string
	Message string
}

func (e *Error) Error() string {
	if e.Message == "" {
		return e.Name
	}
	return e.Name + ": " + e.Message
}

// Conn is one authenticated connection to a message bus.
type Conn struct {
	conn   net.Conn
	reader *bufio.Reader
	serial uint32
}

// Dial connects to the bus at socket, authenticates as this process's uid
// and says Hello.
func Dial(ctx context.Context, socket string) (*Conn, error) {
	var dialer net.Dialer
	raw, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, fmt.Errorf("connect to the system bus: %w", err)
	}
	c := &Conn{conn: raw, reader: bufio.NewReader(raw)}
	if err := c.auth(ctx); err != nil {
		_ = raw.Close()
		return nil, err
	}
	if _, err := c.call(ctx, "org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "Hello", "", nil, 0); err != nil {
		_ = raw.Close()
		return nil, fmt.Errorf("hello: %w", err)
	}
	return c, nil
}

// Close closes the connection.
func (c *Conn) Close() error { return c.conn.Close() }

func (c *Conn) deadline(ctx context.Context) {
	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(deadline)
		return
	}
	_ = c.conn.SetDeadline(time.Time{})
}

func (c *Conn) auth(ctx context.Context) error {
	c.deadline(ctx)
	uid := hex.EncodeToString([]byte(strconv.Itoa(os.Getuid())))
	if _, err := c.conn.Write([]byte("\x00AUTH EXTERNAL " + uid + "\r\n")); err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	line, err := c.reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	if !strings.HasPrefix(line, "OK ") {
		return fmt.Errorf("auth refused: %s", strings.TrimSpace(line))
	}
	if _, err := c.conn.Write([]byte("BEGIN\r\n")); err != nil {
		return fmt.Errorf("auth: %w", err)
	}
	return nil
}

// Call sends one method call that may wait on a polkit card and returns
// when its answer arrives; an error reply is an *Error.
func (c *Conn) Call(ctx context.Context, destination, path, iface, member, signature string, body []byte) error {
	_, err := c.call(ctx, destination, path, iface, member, signature, body, flagAllowInteractive)
	return err
}

func (c *Conn) call(ctx context.Context, destination, path, iface, member, signature string, body []byte, flags byte) ([]byte, error) {
	c.deadline(ctx)
	c.serial++
	serial := c.serial
	if _, err := c.conn.Write(encodeCall(serial, flags, destination, path, iface, member, signature, body)); err != nil {
		return nil, err
	}
	for {
		reply, err := readMessage(c.reader)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, ctxErr
			}
			return nil, err
		}
		if reply.replySerial != serial {
			continue // a signal (NameAcquired) or someone else's answer
		}
		switch reply.kind {
		case typeMethodReturn:
			return reply.body, nil
		case typeError:
			return nil, &Error{Name: reply.errorName, Message: reply.errorMessage()}
		}
	}
}

// encodeCall builds a little-endian method call message.
func encodeCall(serial uint32, flags byte, destination, path, iface, member, signature string, body []byte) []byte {
	var fields encoder
	field := func(code byte, sig string, value string) {
		fields.align(8)
		fields.byte(code)
		fields.signature(sig)
		if sig == "g" {
			fields.signature(value)
		} else {
			fields.string(value)
		}
	}
	field(fieldPath, "o", path)
	field(fieldInterface, "s", iface)
	field(fieldMember, "s", member)
	field(fieldDestination, "s", destination)
	if signature != "" {
		field(fieldSignature, "g", signature)
	}
	var message encoder
	message.buf = append(message.buf, 'l', typeMethodCall, flags, 1)
	message.u32(uint32(len(body)))
	message.u32(serial)
	message.u32(uint32(len(fields.buf)))
	message.buf = append(message.buf, fields.buf...) // fields start at offset 16, already 8-aligned
	message.align(8)
	return append(message.buf, body...)
}

type message struct {
	kind        byte
	replySerial uint32
	errorName   string
	signature   string
	body        []byte
	order       binary.ByteOrder
}

// errorMessage is the first string argument of an error reply, when it has one.
func (m message) errorMessage() string {
	if !strings.HasPrefix(m.signature, "s") || len(m.body) < 4 {
		return ""
	}
	n := m.order.Uint32(m.body)
	if uint64(n)+4 > uint64(len(m.body)) {
		return ""
	}
	return string(m.body[4 : 4+n])
}

func readMessage(r io.Reader) (message, error) {
	head := make([]byte, 16)
	if _, err := io.ReadFull(r, head); err != nil {
		return message{}, err
	}
	var order binary.ByteOrder
	switch head[0] {
	case 'l':
		order = binary.LittleEndian
	case 'B':
		order = binary.BigEndian
	default:
		return message{}, errors.New("bad D-Bus message endianness")
	}
	bodyLen, fieldsLen := order.Uint32(head[4:]), order.Uint32(head[12:])
	padded := (fieldsLen + 7) &^ 7
	if uint64(bodyLen)+uint64(padded) > maxMessage {
		return message{}, errors.New("D-Bus message too large")
	}
	rest := make([]byte, int(padded)+int(bodyLen))
	if _, err := io.ReadFull(r, rest); err != nil {
		return message{}, err
	}
	m := message{kind: head[1], body: rest[padded:], order: order}
	d := decoder{buf: rest[:fieldsLen], order: order, base: 16}
	for d.more() {
		d.align(8)
		code := d.byte()
		sig := d.signature()
		switch sig {
		case "u":
			value := d.u32()
			if code == fieldReplySerial {
				m.replySerial = value
			}
		case "s", "o":
			value := d.string()
			if code == fieldErrorName {
				m.errorName = value
			}
		case "g":
			value := d.signature()
			if code == fieldSignature {
				m.signature = value
			}
		default:
			return message{}, fmt.Errorf("unexpected D-Bus header field type %q", sig)
		}
		if d.err != nil {
			return message{}, d.err
		}
	}
	return m, nil
}
