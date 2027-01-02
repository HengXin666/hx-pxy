package smartpick

import (
	"testing"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
)

func TestScoreParts(t *testing.T) {
	fast := Score(Input{Node: "a", DelayMs: 50, MedianBytesPerSec: FastBytesPerSec, SpeedKnown: true, Band: ipaudit.BandNativeResidential}, DefaultWeights)
	if fast.Latency != 1 || fast.Speed != 1 || fast.Purity != 1 || fast.Total != 100 {
		t.Fatalf("best node = %+v, want every part 1 and total 100", fast)
	}
	slow := Score(Input{Node: "b", DelayMs: 2000, MedianBytesPerSec: 50_000, SpeedKnown: true, Band: ipaudit.BandPolluted}, DefaultWeights)
	if slow.Total != 0 {
		t.Fatalf("worst node = %+v, want total 0", slow)
	}
	unknown := Score(Input{Node: "c", DelayMs: 525, Band: "bogus"}, DefaultWeights)
	if unknown.Speed != UnknownSpeed || unknown.Band != string(ipaudit.BandUnknown) || unknown.Purity != 0.3 || unknown.Latency != 0.5 {
		t.Fatalf("untested node = %+v", unknown)
	}
	// 0.35*0.5 + 0.40*0.5 + 0.25*0.3 = 0.45
	if unknown.Total != 45 {
		t.Fatalf("untested total = %v, want 45", unknown.Total)
	}
	mid := Score(Input{Node: "d", DelayMs: 50, MedianBytesPerSec: 1_118_034, SpeedKnown: true, Band: ipaudit.BandClean}, DefaultWeights)
	if mid.Speed < 0.49 || mid.Speed > 0.51 {
		t.Fatalf("speed on the log midpoint = %v, want 0.5", mid.Speed)
	}
}

func TestRankIsStable(t *testing.T) {
	ranked := Rank([]Input{
		{Node: "b", DelayMs: 100, Band: ipaudit.BandClean},
		{Node: "a", DelayMs: 100, Band: ipaudit.BandClean},
		{Node: "c", DelayMs: 60, Band: ipaudit.BandClean},
	}, DefaultWeights)
	if ranked[0].Node != "c" || ranked[1].Node != "a" || ranked[2].Node != "b" {
		t.Fatalf("rank = %v %v %v", ranked[0].Node, ranked[1].Node, ranked[2].Node)
	}
}

func ranked(scores ...Breakdown) []Breakdown { return scores }

func TestDecideHysteresis(t *testing.T) {
	best, cur := Breakdown{Node: "new", Total: 60}, Breakdown{Node: "old", Total: 50}
	first := Decide("old", ranked(best, cur), Pending{})
	if first.Next != "" || first.Reason != ReasonConfirming || first.Pending != (Pending{Node: "new", Rounds: 1}) {
		t.Fatalf("first better round = %+v, want confirming 1/2", first)
	}
	second := Decide("old", ranked(best, cur), first.Pending)
	if second.Next != "new" || second.Reason != ReasonBetter {
		t.Fatalf("second better round = %+v, want a switch", second)
	}
	// a different challenger starts counting again
	other := Decide("old", ranked(Breakdown{Node: "other", Total: 70}, cur), first.Pending)
	if other.Next != "" || other.Pending != (Pending{Node: "other", Rounds: 1}) {
		t.Fatalf("new challenger = %+v, want 1/2", other)
	}
	// 19% better is within the margin and drops the challenger
	within := Decide("old", ranked(Breakdown{Node: "new", Total: 59.5}, cur), first.Pending)
	if within.Next != "" || within.Reason != ReasonWithinMargin || within.Pending != (Pending{}) {
		t.Fatalf("19%% better = %+v, want within margin", within)
	}
}

func TestDecideEdges(t *testing.T) {
	if got := Decide("old", nil, Pending{}); got.Reason != ReasonNoCandidates || got.Next != "" {
		t.Fatalf("no candidates = %+v", got)
	}
	if got := Decide("gone", ranked(Breakdown{Node: "a", Total: 10}), Pending{}); got.Next != "a" || got.Reason != ReasonCurrentGone {
		t.Fatalf("dead current = %+v, want an immediate switch", got)
	}
	if got := Decide("a", ranked(Breakdown{Node: "a", Total: 10}, Breakdown{Node: "b", Total: 9}), Pending{Node: "b", Rounds: 1}); got.Reason != ReasonKeepBest || got.Pending != (Pending{}) {
		t.Fatalf("current best = %+v", got)
	}
	// a current node scoring 0 is only replaced by one that scores more
	if got := Decide("a", ranked(Breakdown{Node: "b", Total: 0}, Breakdown{Node: "a", Total: 0}), Pending{}); got.Reason != ReasonWithinMargin {
		t.Fatalf("tie at zero = %+v", got)
	}
}
