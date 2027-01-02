package board

import "testing"

func TestSpeedAndVideoSorts(t *testing.T) {
	nodes := []Node{
		{Name: "untested"},
		{Name: "slow", Speed: &Speed{MedianBytesPerSec: 100, VideoMinBytesPerSec: 90, VideoBand: "low"}},
		{Name: "fast", Speed: &Speed{MedianBytesPerSec: 900, VideoMinBytesPerSec: 1_100_000, VideoBand: "1080p"}},
		{Name: "no-video", Speed: &Speed{MedianBytesPerSec: 500, VideoBand: "unknown"}},
		{Name: "hd", Speed: &Speed{MedianBytesPerSec: 400, VideoMinBytesPerSec: 1_500_000, VideoBand: "1080p"}},
	}
	cases := map[string][]string{
		"speed": {"fast", "no-video", "hd", "slow", "untested"},
		"video": {"hd", "fast", "slow", "no-video", "untested"},
	}
	for sort, want := range cases {
		got := Filter(nodes, Query{Sort: sort})
		for i, name := range want {
			if got[i].Name != name {
				t.Fatalf("sort=%s: position %d is %q, want %q", sort, i, got[i].Name, name)
			}
		}
	}
	joined := Join([]Node{{Name: "fast"}, {Name: "other"}}, Joins{Speed: map[string]Speed{"fast": {VideoBand: "4k"}}})
	if joined[0].Speed == nil || joined[0].Speed.VideoBand != "4k" || joined[1].Speed != nil {
		t.Fatalf("join = %+v", joined)
	}
}
