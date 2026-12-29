package usage

import "sort"

// Member is one group member as the health summary needs it.
type Member struct {
	Delay int
	Alive bool
}

// LatencyBucket counts the tested, alive members whose last delay is at most Max milliseconds; Max 0 is the
// open bucket above the last bound.
type LatencyBucket struct {
	Max   int `json:"max"`
	Count int `json:"count"`
}

// Health is a group's member state: alive (tested, answered), dead (failed the last test) and untested,
// with the alive members' delay spread.
type Health struct {
	Size       int             `json:"size"`
	Alive      int             `json:"alive"`
	Dead       int             `json:"dead"`
	Untested   int             `json:"untested"`
	AliveRatio float64         `json:"aliveRatio"`
	P50        int             `json:"p50"`
	P90        int             `json:"p90"`
	Latency    []LatencyBucket `json:"latency"`
}

var latencyBounds = []int{100, 200, 300, 500, 1000, 0}

// GroupHealth summarizes members. AliveRatio is over the tested members, so a never-tested group reads 0.
func GroupHealth(members []Member) Health {
	health := Health{Size: len(members), Latency: make([]LatencyBucket, len(latencyBounds))}
	for index, bound := range latencyBounds {
		health.Latency[index].Max = bound
	}
	delays := make([]int, 0, len(members))
	for _, member := range members {
		switch {
		case !member.Alive:
			health.Dead++
		case member.Delay <= 0:
			health.Untested++
		default:
			health.Alive++
			delays = append(delays, member.Delay)
			health.Latency[latencyIndex(member.Delay)].Count++
		}
	}
	if tested := health.Alive + health.Dead; tested > 0 {
		health.AliveRatio = float64(health.Alive) / float64(tested)
	}
	if len(delays) > 0 {
		sort.Ints(delays)
		health.P50 = delays[(len(delays)-1)*50/100]
		health.P90 = delays[(len(delays)-1)*90/100]
	}
	return health
}

func latencyIndex(delay int) int {
	for index, bound := range latencyBounds {
		if bound != 0 && delay <= bound {
			return index
		}
	}
	return len(latencyBounds) - 1
}
