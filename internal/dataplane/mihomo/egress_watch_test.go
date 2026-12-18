package mihomo

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

type egressStep struct {
	resolved string
	err      error
}

func newEgressWatchManager(spec, start string, steps []egressStep, applyErrs []error) (*Manager, *[]string) {
	manager := &Manager{
		compiler: &Compiler{},
		logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	manager.egress.spec = spec
	manager.egressInterface = start
	manager.compiler.setEgressInterface(start)
	index := 0
	manager.egress.resolve = func(string) (string, error) {
		step := steps[index]
		index++
		return step.resolved, step.err
	}
	applied := []string{}
	manager.egress.apply = func(context.Context) error {
		applied = append(applied, manager.compiler.egressInterface)
		if len(applyErrs) == 0 {
			return nil
		}
		err := applyErrs[0]
		applyErrs = applyErrs[1:]
		return err
	}
	return manager, &applied
}

func assertBinding(t *testing.T, manager *Manager, want string) {
	t.Helper()
	if manager.egressInterface != want || manager.compiler.egressInterface != want {
		t.Fatalf("binding = %q (compiler %q), want %q", manager.egressInterface, manager.compiler.egressInterface, want)
	}
}

// Each case is one enumerated state of the egress watch; the boot race where
// the host TUN comes up after the control plane is "tun appears after startup"
func TestFollowEgressEnumeratedStates(t *testing.T) {
	t.Parallel()
	failure := errors.New("boom")
	cases := []struct {
		name      string
		start     string
		steps     []egressStep
		applyErrs []error
		want      string
		applied   []string
	}{
		{name: "tun appears after startup", start: "", steps: []egressStep{{resolved: "wlo1"}}, want: "wlo1", applied: []string{"wlo1"}},
		{name: "tun goes away", start: "wlo1", steps: []egressStep{{resolved: ""}}, want: "", applied: []string{""}},
		{name: "default route moves", start: "wlo1", steps: []egressStep{{resolved: "enp108s0"}}, want: "enp108s0", applied: []string{"enp108s0"}},
		{name: "unchanged does not re-apply", start: "wlo1", steps: []egressStep{{resolved: "wlo1"}}, want: "wlo1", applied: []string{}},
		{name: "resolve error keeps binding", start: "wlo1", steps: []egressStep{{err: failure}}, want: "wlo1", applied: []string{}},
		{name: "resolve error then recovery", start: "", steps: []egressStep{{err: failure}, {resolved: "wlo1"}}, want: "wlo1", applied: []string{"wlo1"}},
		{name: "apply failure restores and retries", start: "", steps: []egressStep{{resolved: "wlo1"}, {resolved: "wlo1"}}, applyErrs: []error{failure}, want: "wlo1", applied: []string{"wlo1", "wlo1"}},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			manager, applied := newEgressWatchManager("auto", testCase.start, testCase.steps, testCase.applyErrs)
			for range testCase.steps {
				manager.followEgress(context.Background())
				if len(testCase.applyErrs) > 0 && len(*applied) == 1 {
					assertBinding(t, manager, testCase.start)
				}
			}
			assertBinding(t, manager, testCase.want)
			if len(*applied) != len(testCase.applied) {
				t.Fatalf("applied = %q, want %q", *applied, testCase.applied)
			}
			for index := range testCase.applied {
				if (*applied)[index] != testCase.applied[index] {
					t.Fatalf("applied = %q, want %q", *applied, testCase.applied)
				}
			}
		})
	}
}

func TestEgressSpecFollowed(t *testing.T) {
	t.Parallel()
	for spec, want := range map[string]bool{"auto": true, "wlo1": true, " Auto ": true, "off": false, "None": false, "disabled": false, "": false} {
		if got := egressSpecFollowed(spec); got != want {
			t.Fatalf("egressSpecFollowed(%q) = %v, want %v", spec, got, want)
		}
	}
}

func TestRunEgressWatchBlocksUntilCancelWhenOff(t *testing.T) {
	t.Parallel()
	manager, _ := newEgressWatchManager("off", "", nil, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- manager.RunEgressWatch(ctx) }()
	select {
	case <-done:
		t.Fatal("RunEgressWatch returned before cancel; main treats that as shutdown")
	case <-time.After(50 * time.Millisecond):
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("RunEgressWatch() = %v", err)
	}
}
