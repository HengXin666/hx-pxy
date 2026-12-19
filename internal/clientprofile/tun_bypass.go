package clientprofile

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// TUNBypass is traffic that leaves by the physical NIC even while the client
// TUN is on: its source address is the NIC's, not the TUN's. Domains match
// the domain and every subdomain. UIDs are local users whose sockets skip
// the TUN routes.
type TUNBypass struct {
	Domains []string `json:"domains"`
	CIDRs   []string `json:"cidrs"`
	UIDs    []int    `json:"uids"`
}

// Bounds of one bypass list; the route keeper resolves every domain every
// tick, so the domain list stays small.
const (
	MaxTUNBypassDomains = 64
	MaxTUNBypassCIDRs   = 256
	MaxTUNBypassUIDs    = 64
	maxUID              = 1<<32 - 2
)

// ParseTUNBypass validates a bypass list from outside and returns it in
// canonical form: lowercase domains without a leading wildcard, masked
// prefixes, each list deduplicated and sorted, never nil.
/*
客户端 TUN 按域名 / 网段 / UID 真正绕过
.agents/notes/implemented/feature/2026-12-20-client-tun-bypass.md
*/
func ParseTUNBypass(raw TUNBypass) (TUNBypass, error) {
	if len(raw.Domains) > MaxTUNBypassDomains || len(raw.CIDRs) > MaxTUNBypassCIDRs || len(raw.UIDs) > MaxTUNBypassUIDs {
		return TUNBypass{}, fmt.Errorf("%w: at most %d domains, %d cidrs and %d uids", ErrInvalid,
			MaxTUNBypassDomains, MaxTUNBypassCIDRs, MaxTUNBypassUIDs)
	}
	out := TUNBypass{Domains: []string{}, CIDRs: []string{}, UIDs: []int{}}
	for _, value := range raw.Domains {
		domain, err := parseBypassDomain(value)
		if err != nil {
			return TUNBypass{}, err
		}
		out.Domains = append(out.Domains, domain)
	}
	prefixes := make([]netip.Prefix, 0, len(raw.CIDRs))
	for _, value := range raw.CIDRs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		if err != nil {
			return TUNBypass{}, fmt.Errorf("%w: cidr %q: %v", ErrInvalid, value, err)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	slices.SortFunc(prefixes, func(a, b netip.Prefix) int {
		if order := a.Addr().Compare(b.Addr()); order != 0 {
			return order
		}
		return a.Bits() - b.Bits()
	})
	for _, prefix := range slices.Compact(prefixes) {
		out.CIDRs = append(out.CIDRs, prefix.String())
	}
	for _, uid := range raw.UIDs {
		if uid < 0 || uid > maxUID {
			return TUNBypass{}, fmt.Errorf("%w: uid %d is out of range", ErrInvalid, uid)
		}
		out.UIDs = append(out.UIDs, uid)
	}
	slices.Sort(out.Domains)
	out.Domains = slices.Compact(out.Domains)
	slices.Sort(out.UIDs)
	out.UIDs = slices.Compact(out.UIDs)
	return out, nil
}

// parseBypassDomain accepts a hostname, optionally written as "+.x", "*.x"
// or ".x", and returns it lowercase without the wildcard.
func parseBypassDomain(value string) (string, error) {
	domain := strings.ToLower(strings.TrimSpace(value))
	for _, prefix := range []string{"+.", "*.", "."} {
		domain = strings.TrimPrefix(domain, prefix)
	}
	domain = strings.TrimSuffix(domain, ".")
	if domain == "" || len(domain) > 253 {
		return "", fmt.Errorf("%w: domain %q is not a hostname", ErrInvalid, value)
	}
	for _, label := range strings.Split(domain, ".") {
		if !validLabel(label) {
			return "", fmt.Errorf("%w: domain %q is not a hostname", ErrInvalid, value)
		}
	}
	return domain, nil
}

func validLabel(label string) bool {
	if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
		return false
	}
	for _, char := range label {
		if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-' || char == '_') {
			return false
		}
	}
	return true
}

// lists returns the bypass with nil lists as empty ones, for JSON answers.
func (b TUNBypass) lists() TUNBypass {
	if b.Domains == nil {
		b.Domains = []string{}
	}
	if b.CIDRs == nil {
		b.CIDRs = []string{}
	}
	if b.UIDs == nil {
		b.UIDs = []int{}
	}
	return b
}

// SetTUNBypass replaces the bypass list; it applies at once when TUN is on.
func (s *Service) SetTUNBypass(ctx context.Context, raw TUNBypass, expected *uint64) error {
	bypass, err := ParseTUNBypass(raw)
	if err != nil {
		return err
	}
	return s.updateSettings(ctx, expected, func(settings *Settings) error {
		settings.TUNBypass = bypass
		return nil
	})
}
