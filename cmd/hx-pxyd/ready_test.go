package main

import (
	"testing"

	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
)

type fixedStatus mihomo.Status

func (f fixedStatus) Status() mihomo.Status { return mihomo.Status(f) }

func TestDataplaneReadinessFromManagerState(t *testing.T) {
	cases := []struct {
		status           mihomo.Status
		serving, running bool
	}{
		{status: mihomo.Status{State: "idle"}},
		{status: mihomo.Status{State: "running", Running: true}, serving: true, running: true},
		{status: mihomo.Status{State: "failed"}, serving: true},
	}
	for _, tc := range cases {
		serving, running := dataplaneReadiness(fixedStatus(tc.status))()
		if serving != tc.serving || running != tc.running {
			t.Fatalf("%s: serving=%v running=%v, want %v %v", tc.status.State, serving, running, tc.serving, tc.running)
		}
	}
}
