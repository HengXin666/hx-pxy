package node

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

type fakeReferences map[string][]string

func (f fakeReferences) NodeReferences(context.Context) (map[string][]string, error) { return f, nil }

func TestClassifyDead(t *testing.T) {
	now := time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC)
	old, recent := now.Add(-100*time.Hour), now.Add(-time.Hour)
	criteria := CleanupCriteria{MinFailures: 5, DeadFor: 72 * time.Hour}
	cases := []struct {
		name   string
		record store.NodeRecord
		want   string
	}{
		{"failing and old", store.NodeRecord{LifecycleState: "quarantined", ConsecutiveProbeFailures: 5, FirstSeenAt: old}, CleanupReasonProbeFailed},
		{"failing but new", store.NodeRecord{LifecycleState: "quarantined", ConsecutiveProbeFailures: 9, FirstSeenAt: recent}, ""},
		{"few failures", store.NodeRecord{LifecycleState: "degraded", ConsecutiveProbeFailures: 4, FirstSeenAt: old}, ""},
		{"disabled is the admin's call", store.NodeRecord{LifecycleState: "disabled", ConsecutiveProbeFailures: 50, FirstSeenAt: old}, ""},
		{"retired long ago", store.NodeRecord{LifecycleState: "retired", RetiredAt: &old, FirstSeenAt: old}, CleanupReasonRetired},
		{"retired just now", store.NodeRecord{LifecycleState: "retired", RetiredAt: &recent, FirstSeenAt: old}, ""},
		{"retired without time", store.NodeRecord{LifecycleState: "retired", FirstSeenAt: old}, ""},
	}
	for _, test := range cases {
		got, dead := classifyDead(test.record, criteria, now)
		if got != test.want || dead != (test.want != "") {
			t.Errorf("%s: classifyDead = %q, %v; want %q", test.name, got, dead, test.want)
		}
	}
}

func TestNormalizeCleanupCriteria(t *testing.T) {
	got, err := NormalizeCleanupCriteria(CleanupCriteria{})
	if err != nil || got.MinFailures != DefaultCleanupMinFailures || got.DeadFor != DefaultCleanupDeadFor || got.DeadForText != "72h0m0s" {
		t.Fatalf("defaults = %+v, %v", got, err)
	}
	for _, bad := range []CleanupCriteria{{MinFailures: -1}, {MinFailures: 1001}, {DeadFor: time.Minute}, {DeadFor: 9000 * time.Hour}} {
		if _, err := NormalizeCleanupCriteria(bad); !errors.Is(err, ErrInvalidCleanup) {
			t.Errorf("NormalizeCleanupCriteria(%+v) error = %v, want ErrInvalidCleanup", bad, err)
		}
	}
	for text, want := range map[string]time.Duration{"": 0, "48h": 48 * time.Hour, "96": 96 * time.Hour} {
		if got, err := ParseCleanupDeadFor(text); err != nil || got != want {
			t.Errorf("ParseCleanupDeadFor(%q) = %v, %v; want %v", text, got, err, want)
		}
	}
	if _, err := ParseCleanupDeadFor("soon"); !errors.Is(err, ErrInvalidCleanup) {
		t.Errorf("ParseCleanupDeadFor(soon) error = %v", err)
	}
}

// The plan lists a node that failed its probes past the grace period, with its
// source, and marks it skipped while a group still names it; nothing changes.
func TestCleanupPlanIsADryRun(t *testing.T) {
	ctx := context.Background()
	database, nodeID := createCandidateNode(t, ctx)
	defer database.Close()
	prober := &fakeProber{err: errors.New("connection refused")}
	service, err := NewService(database, WithProber(prober))
	if err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 5; attempt++ {
		if _, err := service.Check(ctx, nodeID); err != nil {
			t.Fatal(err)
		}
	}
	plan, err := service.CleanupPlan(ctx, CleanupCriteria{})
	if err != nil || !plan.DryRun || plan.Scanned != 1 || len(plan.Items) != 0 {
		t.Fatalf("plan inside the grace period = %+v, %v; want none listed", plan, err)
	}

	service.now = func() time.Time { return time.Now().Add(73 * time.Hour) }
	plan, err = service.CleanupPlan(ctx, CleanupCriteria{})
	if err != nil || len(plan.Items) != 1 || plan.Removable != 1 {
		t.Fatalf("plan after the grace period = %+v, %v", plan, err)
	}
	item := plan.Items[0]
	if item.NodeID != nodeID || item.Reason != CleanupReasonProbeFailed || item.Action != CleanupActionRemove ||
		item.ConsecutiveFailures != 5 || len(item.Sources) != 1 || item.Sources[0].SubscriptionName != "quality-node" {
		t.Fatalf("item = %+v", item)
	}

	service.SetReferenceLister(fakeReferences{nodeID: {"group-b", "group-a"}})
	plan, err = service.CleanupPlan(ctx, CleanupCriteria{})
	if err != nil || plan.Removable != 0 || plan.Items[0].Action != CleanupActionSkipReferenced ||
		len(plan.Items[0].ReferencedBy) != 2 || plan.Items[0].ReferencedBy[0] != "group-a" {
		t.Fatalf("referenced plan = %+v, %v", plan, err)
	}
	record, err := database.GetNode(ctx, nodeID)
	if err != nil || record.LifecycleState == "retired" || record.LifecycleState == "disabled" {
		t.Fatalf("the dry run changed the node: %+v, %v", record, err)
	}
}
