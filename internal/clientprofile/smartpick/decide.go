package smartpick

// Hysteresis: a slot moves only when the best candidate beats the current
// node by SwitchMargin in ConfirmRounds consecutive rounds, the same
// candidate each time. A current node that is no candidate any more (it did
// not answer, or left the slot) is replaced at once: keeping a dead exit two
// more rounds helps nobody.
const (
	SwitchMargin  = 1.2
	ConfirmRounds = 2
)

// Reasons a round gives for a slot (CLIENT_API §3.15).
const (
	ReasonDisabled     = "disabled"
	ReasonPinned       = "pinned"        // the user picked the node by hand
	ReasonNoGroup      = "no_group"      // the purpose's group is not in the running document
	ReasonNoCandidates = "no_candidates" // nothing in the slot answered
	ReasonKeepBest     = "keep_best"     // the current node is the best
	ReasonWithinMargin = "within_margin" // the best is not SwitchMargin better
	ReasonConfirming   = "confirming"    // better, waiting for the next round
	ReasonBetter       = "switched_better"
	ReasonCurrentGone  = "switched_current_gone"
	ReasonRestored     = "restored_pick" // an apply reset the group; the last pick was put back
	ReasonSwitchFailed = "switch_failed"
	ReasonWaiting      = "waiting" // not evaluated yet
)

// Pending is a challenger waiting out the hysteresis.
type Pending struct {
	Node   string `json:"node"`
	Rounds int    `json:"rounds"`
}

// Decision is what a round does with one slot. Next is empty when it stays.
type Decision struct {
	Next    string
	Reason  string
	Pending Pending
}

// Decide compares the current node with the ranked candidates (Rank order)
// given the challenger carried over from the previous round.
func Decide(current string, ranked []Breakdown, pending Pending) Decision {
	if len(ranked) == 0 {
		return Decision{Reason: ReasonNoCandidates}
	}
	best := ranked[0]
	var now *Breakdown
	for i := range ranked {
		if ranked[i].Node == current {
			now = &ranked[i]
			break
		}
	}
	switch {
	case now == nil:
		return Decision{Next: best.Node, Reason: ReasonCurrentGone}
	case best.Node == current:
		return Decision{Reason: ReasonKeepBest}
	case !(best.Total > now.Total && best.Total >= now.Total*SwitchMargin):
		return Decision{Reason: ReasonWithinMargin}
	}
	rounds := 1
	if pending.Node == best.Node {
		rounds = pending.Rounds + 1
	}
	if rounds >= ConfirmRounds {
		return Decision{Next: best.Node, Reason: ReasonBetter}
	}
	return Decision{Reason: ReasonConfirming, Pending: Pending{Node: best.Node, Rounds: rounds}}
}
