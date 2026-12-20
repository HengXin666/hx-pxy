package mihomo

import "sort"

// memberOrderIsPriority reports whether Mihomo reads meaning into the order
// of a group's members: a select group defaults to its first member and a
// fallback group tries them in order. url-test and every load-balance variant
// (round-robin, consistent-hashing, sticky-sessions) test and pick on their
// own, so for them the order carries no meaning.
func memberOrderIsPriority(strategy string) bool {
	switch strategy {
	case "url-test", "round-robin", "consistent-hashing", "sticky-sessions":
		return false
	}
	return true
}

// stabilizeNodeMembers sorts the node members of a group whose order carries
// no meaning, so latency decides which nodes are kept but not where they sit.
// Without it every probe round reorders the list, changes the document bytes
// and makes Apply reload Mihomo (issue #81). Node member names are
// hx-node-<fingerprint>, optionally with a per-group derived suffix, so the
// sort is by node identity. Hashing load-balance variants also gain from
// this: a stable list keeps each flow on the same node between applies.
func stabilizeNodeMembers(strategy string, nodeMembers []string) {
	if memberOrderIsPriority(strategy) {
		return
	}
	sort.Strings(nodeMembers)
}
