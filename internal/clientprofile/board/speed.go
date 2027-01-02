package board

import "time"

// Speed is a node's newest stored multi-destination speed result (CLIENT_API §3.13)
type Speed struct {
	MedianBytesPerSec   float64   `json:"medianBytesPerSec"`
	MinBytesPerSec      float64   `json:"minBytesPerSec"`
	VideoMinBytesPerSec float64   `json:"videoMinBytesPerSec"`
	VideoBand           string    `json:"videoBand"`
	Source              string    `json:"source"`
	TestedAt            time.Time `json:"testedAt"`
}

var videoBandRank = map[string]int{"4k": 0, "1080p": 1, "720p": 2, "low": 3}

// bySpeed: fastest median first; a node without a result, or one whose test measured nothing, goes last
func bySpeed(a, b *Node) bool {
	sa, sb := speedValue(a, func(s *Speed) float64 { return s.MedianBytesPerSec }), speedValue(b, func(s *Speed) float64 { return s.MedianBytesPerSec })
	return sa > sb
}

// byVideo: best video band first, then the faster slowest video destination; unknown and untested go last
func byVideo(a, b *Node) bool {
	ra, rb := videoRank(a), videoRank(b)
	if ra != rb {
		return ra < rb
	}
	return speedValue(a, func(s *Speed) float64 { return s.VideoMinBytesPerSec }) > speedValue(b, func(s *Speed) float64 { return s.VideoMinBytesPerSec })
}

func speedValue(node *Node, pick func(*Speed) float64) float64 {
	if node.Speed == nil {
		return -1
	}
	return pick(node.Speed)
}

func videoRank(node *Node) int {
	if node.Speed == nil {
		return len(videoBandRank) + 1
	}
	if rank, ok := videoBandRank[node.Speed.VideoBand]; ok {
		return rank
	}
	return len(videoBandRank)
}
