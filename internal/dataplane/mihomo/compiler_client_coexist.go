package mihomo

import (
	"maps"
	"slices"
	"strings"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// CoexistForeignTUN is Coexist.Reason while another program's TUN (Clash
// Verge's Mihomo) owns the default route and the client document runs
// without a TUN of its own.
const CoexistForeignTUN = "foreign_tun"

// CoexistServiceRole is Coexist.Reason in the service role, which makes way
// for whatever proxy the desktop has, TUN or not (clientprofile/role.go).
const CoexistServiceRole = "service_role"

// serviceDroppedKeys are host-wide profile keys the service role leaves
// out: Linux iptables redirection and eBPF hooks take over routing.
var serviceDroppedKeys = []string{"iptables", "ebpf", "routing-mark"}

// coexistDNSMode is the enhanced-mode the client document resolves with
// while it coexists with a foreign TUN.
const coexistDNSMode = "redir-host"

// Coexist is how a client document makes way for a foreign TUN; the zero
// value is the normal document (outbound pinned to the egress interface,
// the profile's own DNS mode).
type Coexist struct {
	// Reason is CoexistForeignTUN, empty when the document does not coexist.
	Reason string `json:"reason,omitempty"`
	// Foreign are the foreign TUN devices seen when it compiled.
	Foreign []string `json:"foreign,omitempty"`
	// SkippedInterface is the egress interface the document did not pin
	// Mihomo's outbound to (interface-name), empty when none was set.
	SkippedInterface string `json:"skipped_interface,omitempty"`
	// DNSMode is the enhanced-mode the document resolves with instead of
	// fake-ip; FakeIPRange is the fake-ip range it dropped, if any.
	DNSMode     string `json:"dns_mode,omitempty"`
	FakeIPRange string `json:"fake_ip_range,omitempty"`
}

func (c Coexist) active() bool { return c.Reason != "" }

func (c Coexist) equal(other Coexist) bool {
	return c.Reason == other.Reason && slices.Equal(c.Foreign, other.Foreign) &&
		c.SkippedInterface == other.SkippedInterface && c.DNSMode == other.DNSMode && c.FakeIPRange == other.FakeIPRange
}

/*
另一个 TUN 占着默认路由时, 客户端文档不绑出口网卡, DNS 不用与之重叠的 fake-ip, 跟系统路由走
.agents/notes/implemented/bug-fix/2026-12-28-coexist-foreign-tun.md
服务角色总是这样出文档, 不碰桌面的路由, DNS 与出口网卡
.agents/notes/implemented/feature/2026-12-29-service-role.md
*/
func (c *Compiler) coexistWithForeignTUN(document map[string]any, client *clientprofile.Document) Coexist {
	if client == nil || client.TUN {
		return Coexist{}
	}
	var foreign []string
	if c.foreignTUNs != nil {
		foreign = c.foreignTUNs()
	}
	result := Coexist{Reason: CoexistForeignTUN, Foreign: slices.Clone(foreign)}
	switch {
	case client.Service:
		result.Reason = CoexistServiceRole
		for _, key := range serviceDroppedKeys {
			delete(document, key)
		}
	case len(foreign) == 0:
		return Coexist{}
	}
	// The other TUN answers DNS with its own fake-ip addresses (Clash Verge
	// hijacks any:53). A dial pinned to the physical interface sends those
	// addresses to the LAN, where nothing answers, so DIRECT and every node
	// dial time out. Through the system routes they reach the other TUN,
	// which maps them back.
	if name, _ := document["interface-name"].(string); name != "" {
		result.SkippedInterface = name
	}
	delete(document, "interface-name")
	dns, ok := document["dns"].(map[string]any)
	if !ok {
		return result
	}
	// A copy: the map may be the profile document's own.
	dns = maps.Clone(dns)
	// Without a TUN of ours nothing hands the system our fake-ip answers, so
	// a fake-ip pool only matters where it overlaps the other TUN's range
	// (both default to 198.18.0.1/16): a connection to one of its addresses
	// through our mixed port is taken for one of ours and fails the lookup.
	if mode, _ := dns["enhanced-mode"].(string); !strings.EqualFold(strings.TrimSpace(mode), "normal") {
		dns["enhanced-mode"] = coexistDNSMode
		result.DNSMode = coexistDNSMode
	}
	if fakeRange, _ := dns["fake-ip-range"].(string); fakeRange != "" {
		result.FakeIPRange = fakeRange
	}
	for key := range dns {
		if strings.HasPrefix(key, "fake-ip-") {
			delete(dns, key)
		}
	}
	// The service role answers no DNS for the host: a listen address would
	// take the port the desktop's own proxy answers on.
	if result.Reason == CoexistServiceRole {
		delete(dns, "listen")
	}
	document["dns"] = dns
	return result
}

// coexistStaleLocked reports a running client document whose coexistence
// with a foreign TUN no longer matches the host: a foreign TUN came up or
// went away since it compiled. A client TUN that is on is the job of the
// withhold / restore branches of reconcileWithheldTUNLocked instead.
func (m *Manager) coexistStaleLocked() bool {
	compiled := m.lastCompiled
	if len(compiled.ClientRuleSources) == 0 || compiled.ClientTUN || m.compiler.foreignTUNs == nil ||
		compiled.Coexist.Reason == CoexistServiceRole {
		return false
	}
	return compiled.Coexist.active() != (len(m.compiler.foreignTUNs()) > 0)
}

// recordCoexistLocked keeps the accepted document's coexistence in the
// status and logs each change: which mode the outbound and DNS run in, and
// why.
func (m *Manager) recordCoexistLocked(coexist Coexist) {
	previous := m.status.Coexist
	m.status.Coexist = coexist
	if coexist.equal(previous) {
		return
	}
	if coexist.Reason == CoexistServiceRole {
		m.logger.Info("Service role: Mihomo leaves the desktop's routes, DNS and outbound interface alone",
			"component", "dataplane", "foreign", coexist.Foreign, "skipped_interface", coexist.SkippedInterface)
		return
	}
	if coexist.active() {
		m.logger.Warn("Another TUN owns the default route; Mihomo coexists with it: outbound follows the system routes, DNS without fake-ip",
			"component", "dataplane", "reason", coexist.Reason, "foreign", coexist.Foreign,
			"skipped_interface", coexist.SkippedInterface, "dns_mode", coexist.DNSMode,
			"dropped_fake_ip_range", coexist.FakeIPRange)
		return
	}
	if previous.active() {
		m.logger.Info("No foreign TUN owns the default route any more; Mihomo runs its normal outbound and DNS again",
			"component", "dataplane", "egress_interface", m.egressInterface)
	}
}
