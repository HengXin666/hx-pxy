package board

import "sort"

const (
	DefaultLimit = 100
	MaxLimit     = 500
	// MaxNames bounds a names-only answer and a batch: the same cap as POST /proxies/delay.
	MaxNames = 20000
)

// Facet is one value of a dimension and how many nodes of the whole board have it.
type Facet struct {
	Key   string `json:"key"`
	Label string `json:"label,omitempty"`
	Count int    `json:"count"`
}

// Facets are the board's filter chips, counted over every node so they do not jump while filtering.
type Facets struct {
	Regions []Facet `json:"regions"`
	Types   []Facet `json:"types"`
	States  []Facet `json:"states"`
	Tags    []Facet `json:"tags"`
	// ExitCountries, Bands and Grades come from the IP audit; "-" / unknown counts the nodes without one
	ExitCountries []Facet `json:"exitCountries"`
	Bands         []Facet `json:"bands"`
	Grades        []Facet `json:"grades"`
	InUse         int     `json:"inUse"`
}

// Page is one page of the filtered board.
type Page struct {
	Total   int    `json:"total"`
	Matched int    `json:"matched"`
	Offset  int    `json:"offset"`
	Limit   int    `json:"limit"`
	Items   []Node `json:"items"`
	Facets  Facets `json:"facets"`
}

// Paginate filters, orders and cuts one page; limit is clamped to 1..MaxLimit.
func Paginate(all []Node, q Query, offset, limit int) Page {
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	offset = max(offset, 0)
	matched := Filter(all, q)
	page := Page{Total: len(all), Matched: len(matched), Offset: offset, Limit: limit, Items: []Node{}, Facets: Count(all)}
	if offset < len(matched) {
		page.Items = matched[offset:min(offset+limit, len(matched))]
	}
	return page
}

// Names is every matched name in board order, at most MaxNames; truncated says some were left out.
func Names(all []Node, q Query) (names []string, truncated bool) {
	matched := Filter(all, q)
	names = make([]string, 0, min(len(matched), MaxNames))
	for i := range matched {
		if len(names) == MaxNames {
			return names, true
		}
		names = append(names, matched[i].Name)
	}
	return names, false
}

// Count tallies the facets of every node.
func Count(all []Node) Facets {
	regions, types, states, tags := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	facets := Facets{}
	for i := range all {
		node := &all[i]
		region := node.Region
		if region == "" {
			region = "-"
		}
		regions[region]++
		if node.Type != "" {
			types[node.Type]++
		}
		states[string(node.State)]++
		seen := map[string]bool{}
		for _, tag := range node.Tags {
			seen[tag] = true
		}
		if node.IP != nil {
			for _, tag := range node.IP.Tags {
				seen[tag] = true
			}
		}
		for tag := range seen {
			tags[tag]++
		}
		if node.Connections > 0 || node.Bytes.Up+node.Bytes.Down > 0 {
			facets.InUse++
		}
	}
	facets.Regions = ranked(regions, func(key string) string {
		if key == "-" {
			return "未知"
		}
		return RegionNames[key]
	})
	facets.Types = ranked(types, nil)
	facets.States = ranked(states, nil)
	facets.Tags = ranked(tags, nil)
	facets.ExitCountries, facets.Bands, facets.Grades = countAudit(all)
	return facets
}

// ranked orders a tally by count, then key.
func ranked(counts map[string]int, label func(string) string) []Facet {
	out := make([]Facet, 0, len(counts))
	for key, count := range counts {
		facet := Facet{Key: key, Count: count}
		if label != nil {
			facet.Label = label(key)
		}
		out = append(out, facet)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].Count != out[b].Count {
			return out[a].Count > out[b].Count
		}
		return out[a].Key < out[b].Key
	})
	return out
}
