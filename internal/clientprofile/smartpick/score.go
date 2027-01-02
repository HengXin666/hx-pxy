// Package smartpick scores the nodes of one smart selection slot and decides
// whether the slot moves, from data hx-pxy already keeps: the URL test delay,
// the stored speed result and the IP audit's purity band. It is pure: the
// client service gathers the inputs and applies the decision.
package smartpick

import (
	"math"
	"sort"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
)

// Weights are how much each part counts toward the total; they add up to 1.
type Weights struct {
	Latency float64 `json:"latency"`
	Speed   float64 `json:"speed"`
	Purity  float64 `json:"purity"`
}

// DefaultWeights: throughput counts most, since a slot is picked for what it
// carries; latency next; purity decides between otherwise equal exits.
var DefaultWeights = Weights{Latency: 0.35, Speed: 0.40, Purity: 0.25}

// Scales of the parts (docs/CLIENT.md, 智能选配).
const (
	// A delay at or under BestDelayMs scores 1, at or over WorstDelayMs 0, linear between.
	BestDelayMs  = 50
	WorstDelayMs = 1000
	// A median at or under SlowBytesPerSec (~0.8 Mbps) scores 0, at or over FastBytesPerSec (100 Mbps) 1,
	// on a log scale between, so 1 to 10 MB/s weighs as much as 10 to 100 MB/s would.
	SlowBytesPerSec = 100_000
	FastBytesPerSec = 12_500_000
	// UnknownSpeed is the speed part of a node without a stored result: neither rewarded nor sunk.
	UnknownSpeed = 0.5
)

// purityScore is the purity part of each band; unknown is never clean.
var purityScore = map[ipaudit.Band]float64{
	ipaudit.BandNativeResidential: 1.0,
	ipaudit.BandClean:             0.8,
	ipaudit.BandFair:              0.5,
	ipaudit.BandUnknown:           0.3,
	ipaudit.BandPolluted:          0,
}

// Input is one candidate as the service read it. DelayMs > 0 is a node that
// answered the URL test; the service never passes one that did not.
type Input struct {
	Node              string
	DelayMs           int
	MedianBytesPerSec float64
	SpeedKnown        bool
	Band              ipaudit.Band
}

// Breakdown is one candidate's score: each part 0..1 and Total 0..100.
type Breakdown struct {
	Node              string  `json:"node"`
	DelayMs           int     `json:"delayMs"`
	MedianBytesPerSec float64 `json:"medianBytesPerSec"`
	SpeedKnown        bool    `json:"speedKnown"`
	Band              string  `json:"band"`
	Latency           float64 `json:"latency"`
	Speed             float64 `json:"speed"`
	Purity            float64 `json:"purity"`
	Total             float64 `json:"total"`
}

// Score weighs one candidate.
/*
智能选配: 每个用途 × 地区槽按延迟, 网速, 纯净档打分, 连续两轮好 20% 才换, 手选钉住
.agents/notes/implemented/feature/2027-01-02-smart-pick.md
*/
func Score(in Input, w Weights) Breakdown {
	out := Breakdown{Node: in.Node, DelayMs: in.DelayMs, MedianBytesPerSec: in.MedianBytesPerSec, SpeedKnown: in.SpeedKnown,
		Band: string(in.Band)}
	out.Latency = clamp(float64(WorstDelayMs-in.DelayMs) / float64(WorstDelayMs-BestDelayMs))
	out.Speed = UnknownSpeed
	if in.SpeedKnown {
		out.Speed = 0
		if in.MedianBytesPerSec > 0 {
			out.Speed = clamp(math.Log10(in.MedianBytesPerSec/SlowBytesPerSec) / math.Log10(FastBytesPerSec/SlowBytesPerSec))
		}
	}
	band := in.Band
	if _, ok := purityScore[band]; !ok {
		band, out.Band = ipaudit.BandUnknown, string(ipaudit.BandUnknown)
	}
	out.Purity = purityScore[band]
	out.Total = round2(100 * (w.Latency*out.Latency + w.Speed*out.Speed + w.Purity*out.Purity))
	out.Latency, out.Speed, out.Purity = round2(out.Latency), round2(out.Speed), round2(out.Purity)
	return out
}

// Rank scores every candidate, best first: higher total, then lower delay,
// then name, so the same inputs always rank the same.
func Rank(inputs []Input, w Weights) []Breakdown {
	out := make([]Breakdown, 0, len(inputs))
	for _, in := range inputs {
		out = append(out, Score(in, w))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Total != out[j].Total {
			return out[i].Total > out[j].Total
		}
		if out[i].DelayMs != out[j].DelayMs {
			return out[i].DelayMs < out[j].DelayMs
		}
		return out[i].Node < out[j].Node
	})
	return out
}

func clamp(value float64) float64 { return math.Max(0, math.Min(1, value)) }

func round2(value float64) float64 { return math.Round(value*100) / 100 }
