//go:build linux

package mihomo

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

// netlinkRuleTable reads and changes policy routing rules with raw
// rtnetlink messages (RTM_GETRULE / RTM_NEWRULE / RTM_DELRULE), the same
// requests `ip rule` sends. One short-lived socket per request.
type netlinkRuleTable struct{}

func newSystemRuleTable() ruleTable { return netlinkRuleTable{} }

// nlaTypeMask clears the NLA_F_NESTED and NLA_F_NET_BYTEORDER bits.
const nlaTypeMask = 0x3fff

// fibRuleHeaderSize is sizeof(struct fib_rule_hdr).
const fibRuleHeaderSize = 12

const netlinkTimeout = 5 * time.Second

var netlinkSequence atomic.Uint32

func (netlinkRuleTable) List(ctx context.Context) ([]fibRule, error) {
	payloads, err := netlinkRequest(ctx, unix.RTM_GETRULE, unix.NLM_F_DUMP, make([]byte, fibRuleHeaderSize))
	if err != nil {
		return nil, err
	}
	rules := make([]fibRule, 0, len(payloads))
	for _, payload := range payloads {
		if rule, ok := parseFIBRule(payload); ok {
			rules = append(rules, rule)
		}
	}
	return rules, nil
}

func (netlinkRuleTable) Add(ctx context.Context, rule fibRule) error {
	_, err := netlinkRequest(ctx, unix.RTM_NEWRULE, unix.NLM_F_CREATE|unix.NLM_F_EXCL, encodeFIBRule(rule))
	if errors.Is(err, unix.EEXIST) {
		return nil
	}
	return err
}

func (netlinkRuleTable) Del(ctx context.Context, rule fibRule) error {
	_, err := netlinkRequest(ctx, unix.RTM_DELRULE, 0, encodeFIBRule(rule))
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	return err
}

// encodeFIBRule is struct fib_rule_hdr plus FRA_DST, FRA_PRIORITY,
// FRA_TABLE and FRA_PROTOCOL, action FR_ACT_TO_TBL.
func encodeFIBRule(rule fibRule) []byte {
	addr := rule.Dst.Addr()
	family := byte(unix.AF_INET6)
	if addr.Is4() {
		family = unix.AF_INET
	}
	header := make([]byte, fibRuleHeaderSize)
	header[0] = family
	header[1] = byte(rule.Dst.Bits())
	if rule.Table < 256 {
		header[4] = byte(rule.Table)
	}
	header[7] = unix.FR_ACT_TO_TBL
	message := header
	message = appendAttribute(message, unix.FRA_DST, addr.AsSlice())
	message = appendAttribute(message, unix.FRA_PRIORITY, binary.NativeEndian.AppendUint32(nil, rule.Priority))
	message = appendAttribute(message, unix.FRA_TABLE, binary.NativeEndian.AppendUint32(nil, rule.Table))
	message = appendAttribute(message, unix.FRA_PROTOCOL, []byte{rule.Protocol})
	return message
}

func appendAttribute(message []byte, kind uint16, value []byte) []byte {
	length := unix.SizeofRtAttr + len(value)
	message = binary.NativeEndian.AppendUint16(message, uint16(length))
	message = binary.NativeEndian.AppendUint16(message, kind)
	message = append(message, value...)
	for len(message)%unix.NLMSG_ALIGNTO != 0 {
		message = append(message, 0)
	}
	return message
}

// parseFIBRule reads the fields the keeper needs from one RTM_NEWRULE
// payload; a rule without a destination is someone else's and kept as is.
func parseFIBRule(payload []byte) (fibRule, bool) {
	if len(payload) < fibRuleHeaderSize {
		return fibRule{}, false
	}
	rule := fibRule{Table: uint32(payload[4])}
	dstBits := int(payload[1])
	var dst netip.Addr
	for rest := payload[fibRuleHeaderSize:]; len(rest) >= unix.SizeofRtAttr; {
		length := int(binary.NativeEndian.Uint16(rest[0:2]))
		kind := binary.NativeEndian.Uint16(rest[2:4]) & nlaTypeMask
		if length < unix.SizeofRtAttr || length > len(rest) {
			break
		}
		value := rest[unix.SizeofRtAttr:length]
		switch kind {
		case unix.FRA_DST:
			dst, _ = netip.AddrFromSlice(value)
		case unix.FRA_PRIORITY:
			if len(value) >= 4 {
				rule.Priority = binary.NativeEndian.Uint32(value)
			}
		case unix.FRA_TABLE:
			if len(value) >= 4 {
				rule.Table = binary.NativeEndian.Uint32(value)
			}
		case unix.FRA_PROTOCOL:
			if len(value) >= 1 {
				rule.Protocol = value[0]
			}
		}
		aligned := (length + unix.NLMSG_ALIGNTO - 1) &^ (unix.NLMSG_ALIGNTO - 1)
		if aligned > len(rest) {
			break
		}
		rest = rest[aligned:]
	}
	if dst.IsValid() {
		rule.Dst = netip.PrefixFrom(dst, dstBits)
	}
	return rule, true
}

// netlinkRequest sends one request and returns the payloads of a dump, or
// waits for the acknowledgement of a change. EPERM / EACCES become
// errRoutePermission. Bounded by netlinkTimeout and ctx.
func netlinkRequest(ctx context.Context, kind uint16, flags uint16, payload []byte) ([][]byte, error) {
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
		return nil, fmt.Errorf("set netlink timeout: %w", err)
	}
	if err := unix.Bind(fd, &unix.SockaddrNetlink{Family: unix.AF_NETLINK}); err != nil {
		return nil, fmt.Errorf("bind netlink socket: %w", err)
	}
	sequence := netlinkSequence.Add(1)
	dump := flags&unix.NLM_F_DUMP == unix.NLM_F_DUMP
	if !dump {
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
		return nil, netlinkError(err)
	}
	var payloads [][]byte
	buffer := make([]byte, 1<<16)
	// A rule dump is a few pages; 1024 reads is far beyond any real table.
	for range 1024 {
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
				code := int32(binary.NativeEndian.Uint32(body[0:4]))
				if code == 0 {
					return payloads, nil
				}
				return nil, netlinkError(unix.Errno(-code))
			default:
				payloads = append(payloads, append([]byte(nil), body...))
			}
		}
	}
	return nil, errors.New("netlink answer did not end")
}

func netlinkError(err error) error {
	if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
		return fmt.Errorf("%w: %v", errRoutePermission, err)
	}
	return err
}
