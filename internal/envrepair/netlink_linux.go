//go:build linux

package envrepair

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

// The rules are read, deleted and put back as raw rtnetlink payloads, the
// same messages `ip rule` sends: a dumped rule deleted with its whole
// payload matches only itself, and the same payload re-adds it on undo.

const (
	fibRuleHeaderSize = 12 // sizeof(struct fib_rule_hdr)
	rtMessageSize     = 12 // sizeof(struct rtmsg)
	nlaTypeMask       = 0x3fff
	netlinkTimeout    = 5 * time.Second
	// maxNetlinkReads bounds one dump; a full route table is far below it.
	maxNetlinkReads = 4096
)

var netlinkSequence atomic.Uint32

func listRules(ctx context.Context) ([]Rule, error) {
	payloads, err := netlinkRequest(ctx, unix.RTM_GETRULE, unix.NLM_F_DUMP, make([]byte, fibRuleHeaderSize))
	if err != nil {
		return nil, err
	}
	rules := make([]Rule, 0, len(payloads))
	for _, payload := range payloads {
		if len(payload) < fibRuleHeaderSize {
			continue
		}
		rule := Rule{Family: payload[0], Table: uint32(payload[4]), Raw: payload}
		eachAttribute(payload[fibRuleHeaderSize:], func(kind uint16, value []byte) {
			switch {
			case kind == unix.FRA_PRIORITY && len(value) >= 4:
				rule.Priority = binary.NativeEndian.Uint32(value)
			case kind == unix.FRA_TABLE && len(value) >= 4:
				rule.Table = binary.NativeEndian.Uint32(value)
			case kind == unix.FRA_PROTOCOL && len(value) >= 1:
				rule.Protocol = value[0]
			}
		})
		rules = append(rules, rule)
	}
	return rules, nil
}

// countRoutes counts the routes of every table, both families.
func countRoutes(ctx context.Context) (map[uint32]int, error) {
	payloads, err := netlinkRequest(ctx, unix.RTM_GETROUTE, unix.NLM_F_DUMP, make([]byte, rtMessageSize))
	if err != nil {
		return nil, err
	}
	counts := map[uint32]int{}
	for _, payload := range payloads {
		if len(payload) < rtMessageSize {
			continue
		}
		table := uint32(payload[4])
		eachAttribute(payload[rtMessageSize:], func(kind uint16, value []byte) {
			if kind == unix.RTA_TABLE && len(value) >= 4 {
				table = binary.NativeEndian.Uint32(value)
			}
		})
		counts[table]++
	}
	return counts, nil
}

func changeRule(ctx context.Context, raw []byte, add bool) error {
	if len(raw) < fibRuleHeaderSize {
		return errors.New("malformed ip rule")
	}
	if add {
		_, err := netlinkRequest(ctx, unix.RTM_NEWRULE, unix.NLM_F_CREATE|unix.NLM_F_EXCL, raw)
		if errors.Is(err, unix.EEXIST) {
			return nil
		}
		return err
	}
	_, err := netlinkRequest(ctx, unix.RTM_DELRULE, 0, raw)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	return err
}

func eachAttribute(rest []byte, visit func(kind uint16, value []byte)) {
	for len(rest) >= unix.SizeofRtAttr {
		length := int(binary.NativeEndian.Uint16(rest[0:2]))
		if length < unix.SizeofRtAttr || length > len(rest) {
			return
		}
		visit(binary.NativeEndian.Uint16(rest[2:4])&nlaTypeMask, rest[unix.SizeofRtAttr:length])
		aligned := (length + unix.NLMSG_ALIGNTO - 1) &^ (unix.NLMSG_ALIGNTO - 1)
		if aligned >= len(rest) {
			return
		}
		rest = rest[aligned:]
	}
}

// netlinkRequest sends one request and returns a dump's payloads, or waits
// for a change's acknowledgement. EPERM / EACCES become ErrPrivilege.
func netlinkRequest(ctx context.Context, kind, flags uint16, payload []byte) ([][]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW|unix.SOCK_CLOEXEC, unix.NETLINK_ROUTE)
	if err != nil {
		return nil, fmt.Errorf("open netlink socket: %w", err)
	}
	defer unix.Close(fd)
	timeout := netlinkTimeout
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < timeout {
		timeout = max(time.Until(deadline), time.Millisecond)
	}
	timeval := unix.NsecToTimeval(timeout.Nanoseconds())
	if err := unix.SetsockoptTimeval(fd, unix.SOL_SOCKET, unix.SO_RCVTIMEO, &timeval); err != nil {
		return nil, err
	}
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, err
	}
	sequence := netlinkSequence.Add(1)
	if flags&unix.NLM_F_DUMP != unix.NLM_F_DUMP {
		flags |= unix.NLM_F_ACK
	}
	message := make([]byte, 0, unix.SizeofNlMsghdr+len(payload))
	message = binary.NativeEndian.AppendUint32(message, uint32(unix.SizeofNlMsghdr+len(payload)))
	message = binary.NativeEndian.AppendUint16(message, kind)
	message = binary.NativeEndian.AppendUint16(message, flags|unix.NLM_F_REQUEST)
	message = binary.NativeEndian.AppendUint32(message, sequence)
	message = binary.NativeEndian.AppendUint32(message, 0)
	message = append(message, payload...)
	if err := unix.Sendto(fd, message, 0, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, permission(err)
	}
	var payloads [][]byte
	buffer := make([]byte, 1<<16)
	for range maxNetlinkReads {
		size, _, err := unix.Recvfrom(fd, buffer, 0)
		if err != nil {
			return nil, fmt.Errorf("read netlink answer: %w", err)
		}
		for rest := buffer[:size]; len(rest) >= unix.SizeofNlMsghdr; {
			length := int(binary.NativeEndian.Uint32(rest[0:4]))
			if length < unix.SizeofNlMsghdr || length > len(rest) {
				return nil, errors.New("malformed netlink answer")
			}
			msgType := binary.NativeEndian.Uint16(rest[4:6])
			msgSequence := binary.NativeEndian.Uint32(rest[8:12])
			body := rest[unix.SizeofNlMsghdr:length]
			aligned := (length + unix.NLMSG_ALIGNTO - 1) &^ (unix.NLMSG_ALIGNTO - 1)
			rest = rest[min(aligned, len(rest)):]
			if msgSequence != sequence {
				continue
			}
			switch msgType {
			case unix.NLMSG_DONE:
				return payloads, nil
			case unix.NLMSG_ERROR:
				if len(body) < 4 {
					return nil, errors.New("short netlink error")
				}
				if code := int32(binary.NativeEndian.Uint32(body[0:4])); code != 0 {
					return nil, permission(unix.Errno(-code))
				}
				return payloads, nil
			default:
				payloads = append(payloads, append([]byte(nil), body...))
			}
		}
	}
	return nil, errors.New("netlink answer did not end")
}
