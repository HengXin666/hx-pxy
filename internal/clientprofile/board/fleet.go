// Package board is the 节点 board: every leaf node of the running profile in one table, joined with who uses
// it, its last test, the groups it sits in, its IP audit and the user's own tags, filtered and paged on the
// daemon so the client never holds seven thousand rows. Pure functions; clientprofile feeds them.
package board

import (
	"sort"
	"strings"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile/groupsdelta"
	"github.com/HengXin666/hx-pxy/internal/clientprofile/usage"
)

// State is a node's health as the board sorts it.
type State string

const (
	StateAlive    State = "alive"
	StateDead     State = "dead"
	StateUntested State = "untested"
	// StateDisabled: the user turned it off; the proxies layer deletes it, so it is in no group.
	StateDisabled State = "disabled"
)

// maxGroupsPerNode bounds the group names one row carries; GroupCount has the rest.
const maxGroupsPerNode = 4

// IP is a node's stored IP audit summary (CLIENT_API §3.12).
type IP struct {
	ExitIP    string    `json:"exitIp"`
	Type      string    `json:"type"`
	Grade     string    `json:"grade"`
	Tags      []string  `json:"tags"`
	Country   string    `json:"country"` // located country of the exit, ISO alpha-2
	Origin    string    `json:"origin"`  // native | broadcast | unknown
	Band      string    `json:"band"`    // purity band, see ipaudit.Bands
	CheckedAt time.Time `json:"checkedAt"`
}

// Node is one row of the board.
type Node struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Region string `json:"region"`
	// ExitCountry is where the IP audit located the exit, empty before one; Region only reads the name
	ExitCountry string `json:"exitCountry"`
	// Band is the purity band of the IP audit; unknown before one
	Band       string     `json:"band"`
	State      State      `json:"state"`
	Delay      int        `json:"delay"`
	TestedAt   *time.Time `json:"testedAt"`
	Groups     []string   `json:"groups"`
	GroupCount int        `json:"groupCount"`
	Tags       []string   `json:"tags"`
	IP         *IP        `json:"ip"`
	Speed      *Speed     `json:"speed"`
	// Connections, Rate and Consumers are the newest traffic sample; Bytes and Recent cover the window.
	Connections int           `json:"connections"`
	Rate        usage.Counter `json:"rate"`
	Bytes       usage.Counter `json:"bytes"`
	Consumers   []string      `json:"consumers"`
	Recent      []string      `json:"recent"`

	memberOf []string // every group, for the group filter; Groups shows the first few
}

// Joins is what changes between two reads of the same group list: traffic, audits and tags.
type Joins struct {
	Usage map[string]usage.FlowView
	IP    map[string]IP
	Tags  map[string][]string
	Speed map[string]Speed
}

// builtins are Mihomo's own outbounds; they are members, not nodes.
var builtins = map[string]bool{"direct": true, "reject": true, "reject-drop": true, "pass": true, "compatible": true, "dns": true}

// Build lists every leaf node once, in the order the groups first name them, then the disabled ones. It
// only reads the group list, so a caller keeps its answer until the list changes and calls Join per request.
/*
节点看板的行: 组列表里每个叶子节点去重, 组列表变了才重建, 每次请求只 Join
.agents/notes/implemented/feature/2026-12-30-node-board.md
.agents/notes/implemented/feature/2027-01-01-client-global-slim.md
*/
func Build(groups []groupsdelta.Group, disabled []string) []Node {
	groupNames := make(map[string]bool, len(groups))
	for _, group := range groups {
		groupNames[group.Name] = true
	}
	index := map[string]int{}
	nodes := []Node{}
	for _, group := range groups {
		if group.Name == "GLOBAL" {
			continue // GLOBAL holds everything; it says nothing about where a node is used
		}
		for _, member := range group.All {
			if groupNames[member.Name] || builtins[member.Type] {
				continue
			}
			at, seen := index[member.Name]
			if !seen {
				at = len(nodes)
				index[member.Name] = at
				nodes = append(nodes, newNode(member))
			}
			node := &nodes[at]
			node.GroupCount++
			node.memberOf = append(node.memberOf, group.Name)
			if len(node.Groups) < maxGroupsPerNode {
				node.Groups = append(node.Groups, group.Name)
			}
		}
	}
	for _, group := range groups { // a profile without groups still has GLOBAL
		if group.Name != "GLOBAL" || len(nodes) > 0 {
			continue
		}
		for _, member := range group.All {
			if _, seen := index[member.Name]; !seen && !groupNames[member.Name] && !builtins[member.Type] && member.Origin != "egress" {
				index[member.Name] = len(nodes)
				nodes = append(nodes, newNode(member))
			}
		}
	}
	for _, name := range disabled {
		if _, seen := index[name]; !seen {
			index[name] = len(nodes)
			nodes = append(nodes, Node{Name: name, Region: RegionOf(name), State: StateDisabled, Groups: []string{}})
		}
	}
	return nodes
}

// Join copies the board with the joins filled in; the board itself is not changed.
func Join(board []Node, joins Joins) []Node {
	nodes := make([]Node, len(board))
	copy(nodes, board)
	for i := range nodes {
		join(&nodes[i], joins)
	}
	return nodes
}

func newNode(member groupsdelta.GroupMember) Node {
	node := Node{Name: member.Name, Type: member.Type, Region: RegionOf(member.Name), Delay: member.Delay, Groups: []string{}}
	switch {
	case !member.Alive:
		node.State = StateDead
	case member.Delay > 0:
		node.State = StateAlive
	default:
		node.State = StateUntested
	}
	if member.Tested > 0 {
		at := time.Unix(member.Tested, 0).UTC()
		node.TestedAt = &at
	}
	return node
}

func join(node *Node, in Joins) {
	node.Tags = append([]string{}, in.Tags[node.Name]...)
	node.ExitCountry, node.Band = "", BandUnknown
	if ip, ok := in.IP[node.Name]; ok {
		copied := ip
		node.IP = &copied
		node.ExitCountry = strings.ToUpper(ip.Country)
		if ip.Band != "" {
			node.Band = ip.Band
		}
	}
	if speed, ok := in.Speed[node.Name]; ok {
		node.Speed = &speed
	}
	node.Consumers, node.Recent = []string{}, []string{}
	if flow, ok := in.Usage[node.Name]; ok {
		node.Connections, node.Rate, node.Bytes = flow.Connections, flow.Rate, flow.Bytes
		node.Consumers = append(node.Consumers, flow.Consumers...)
		node.Recent = append(node.Recent, flow.Recent...)
	}
}

// Query is a filter of the board; every set field must match.
type Query struct {
	Q      string // case-insensitive in the name, type or a tag
	Region string // ISO code; "-" is nodes whose name names no region
	// ExitCountry is the audited exit's ISO code; "-" is nodes not located yet
	ExitCountry string
	Band        string // a purity band id
	Grade       string // A..F or unknown; unknown also matches nodes never audited
	Type        string
	State       State
	Tag         string // a user tag or an IP audit tag
	Group       string
	Consumer    string // a consumer key, live or in the window
	InUse       bool   // carried traffic in the window or now
	Sort        string // name | delay | traffic | tested | speed | video; empty keeps the profile's order
}

// Matches reports whether a node passes every set field of q.
func (q Query) Matches(node *Node) bool {
	if q.Region != "" && !(q.Region == "-" && node.Region == "") && node.Region != strings.ToUpper(q.Region) {
		return false
	}
	if !q.matchesAudit(node) {
		return false
	}
	if q.Type != "" && node.Type != strings.ToLower(q.Type) {
		return false
	}
	if q.State != "" && node.State != q.State {
		return false
	}
	if q.Tag != "" && !hasTag(node, q.Tag) {
		return false
	}
	if q.Group != "" && !contains(node.memberOf, q.Group) {
		return false
	}
	if q.Consumer != "" && !contains(node.Consumers, q.Consumer) && !contains(node.Recent, q.Consumer) {
		return false
	}
	if q.InUse && node.Connections == 0 && node.Bytes.Up+node.Bytes.Down == 0 {
		return false
	}
	if q.Q != "" {
		needle := strings.ToLower(q.Q)
		if !strings.Contains(strings.ToLower(node.Name), needle) && !strings.Contains(node.Type, needle) && !hasTag(node, needle) {
			return false
		}
	}
	return true
}

func hasTag(node *Node, tag string) bool {
	if contains(node.Tags, tag) {
		return true
	}
	return node.IP != nil && contains(node.IP.Tags, tag)
}

func contains(values []string, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

// Filter keeps the nodes q matches and orders them by q.Sort (empty: the ones in use now first, busiest first);
// ties keep the profile's order.
func Filter(nodes []Node, q Query) []Node {
	out := make([]Node, 0, len(nodes))
	for i := range nodes {
		if q.Matches(&nodes[i]) {
			out = append(out, nodes[i])
		}
	}
	less := sorters[q.Sort]
	if less != nil {
		sort.SliceStable(out, func(a, b int) bool { return less(&out[a], &out[b]) })
	}
	return out
}

var sorters = map[string]func(a, b *Node) bool{
	// default: who uses which node is the point of the board, so live nodes lead; idle ones keep the profile's order
	"": func(a, b *Node) bool {
		return a.Rate.Up+a.Rate.Down > b.Rate.Up+b.Rate.Down
	},
	"name": func(a, b *Node) bool { return a.Name < b.Name },
	// delay: fastest alive first, then untested, then dead and disabled
	"delay": func(a, b *Node) bool {
		ra, rb := delayRank(a), delayRank(b)
		if ra != rb {
			return ra < rb
		}
		return a.Delay < b.Delay
	},
	"traffic": func(a, b *Node) bool {
		ta, tb := a.Rate.Up+a.Rate.Down, b.Rate.Up+b.Rate.Down
		if ta != tb {
			return ta > tb
		}
		return a.Bytes.Up+a.Bytes.Down > b.Bytes.Up+b.Bytes.Down
	},
	"speed": bySpeed,
	"video": byVideo,
	// tested: most recently tested first, never tested last
	"tested": func(a, b *Node) bool {
		if (a.TestedAt == nil) != (b.TestedAt == nil) {
			return a.TestedAt != nil
		}
		return a.TestedAt != nil && a.TestedAt.After(*b.TestedAt)
	},
}

func delayRank(node *Node) int {
	switch node.State {
	case StateAlive:
		return 0
	case StateUntested:
		return 1
	case StateDead:
		return 2
	}
	return 3
}
