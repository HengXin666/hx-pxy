package listener

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

type usageRows struct {
	rows  []store.ListenerUsageRecord
	since time.Time
}

func (u usageRows) ListListenerUsage(context.Context) ([]store.ListenerUsageRecord, error) {
	return u.rows, nil
}

func (u usageRows) SharedMemberTrackingSince(context.Context) (time.Time, error) { return u.since, nil }

var usageNow = time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)

func day(n int) time.Time { return usageNow.Add(-time.Duration(n) * 24 * time.Hour) }

// The owner's 中转 page after upgrading: dedicated listeners counted since
// they were made, shared members only since the upgrade two days ago.
func usageShape() (*UsageService, *repinRepository, *testReconciler) {
	member := func(id string, created time.Time) store.ListenerRecord {
		return store.ListenerRecord{ID: id, Name: id, Kind: "mixed", SharedInbound: SharedInboundStandardOwner, AuthMode: "userpass", CreatedAt: created, Version: 1}
	}
	dedicated := func(id string, created time.Time) store.ListenerRecord {
		return store.ListenerRecord{ID: id, Name: id, Kind: "mixed", CreatedAt: created, Version: 1}
	}
	repository := &repinRepository{listeners: []store.ListenerRecord{
		dedicated("old-idle", day(90)),
		dedicated("old-used", day(90)),
		dedicated("young", day(5)),
		member("member-never", day(60)),
		member("member-used", day(60)),
		dedicated("busy", day(90)),
		{ID: "carrier", Name: "hx-shared-inbound-standard", Kind: "mixed", SharedInbound: SharedInboundStandardOwner, CreatedAt: day(90), Version: 1},
	}}
	usage := usageRows{since: day(2), rows: []store.ListenerUsageRecord{
		{ListenerID: "old-idle", UploadBytes: 10, ConnectionCount: 1, LastUsedAt: day(40)},
		{ListenerID: "old-used", UploadBytes: 10, ConnectionCount: 1, LastUsedAt: day(1)},
		{ListenerID: "member-used", UploadBytes: 5, ConnectionCount: 3, LastUsedAt: day(1)},
		{ListenerID: "busy", ActiveConnections: 2, LastUsedAt: day(45)},
	}}
	reconciler := &testReconciler{}
	listeners := &Service{repository: repository, reconciler: reconciler, now: func() time.Time { return usageNow }}
	service, _ := NewUsageService(listeners, usage)
	return service, repository, reconciler
}

func TestUsageCountsSharedMembersFromTheUpgrade(t *testing.T) {
	t.Parallel()
	service, _, _ := usageShape()
	items, since, err := service.Usage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !since.Equal(day(2)) || len(items) != 7 {
		t.Fatalf("since = %s, items = %d", since, len(items))
	}
	got := map[string]Usage{}
	for _, item := range items {
		got[item.ListenerID] = item
	}
	if !got["member-never"].TrackedSince.Equal(day(2)) || got["member-never"].LastUsedAt != nil {
		t.Fatalf("a shared member is counted from the upgrade, not its creation: %+v", got["member-never"])
	}
	if !got["old-idle"].TrackedSince.Equal(day(90)) || !got["old-idle"].LastUsedAt.Equal(day(40)) {
		t.Fatalf("a dedicated listener keeps its history: %+v", got["old-idle"])
	}
}

func TestDeleteUnusedRefusesAnythingStillUsedOrNotCountedLongEnough(t *testing.T) {
	t.Parallel()
	for _, refused := range []struct {
		id   string
		days int
	}{
		{"old-used", 30},     // used yesterday
		{"busy", 30},         // a connection is open right now
		{"young", 30},        // made 5 days ago: 30 idle days cannot be known
		{"member-never", 30}, // counted for 2 days only
		{"carrier", 0},       // the shared port itself
		{"ghost", 0},         // gone
		{"old-idle", 0},      // used, so not "never"
	} {
		service, repository, reconciler := usageShape()
		_, err := service.DeleteUnused(context.Background(), []string{"old-idle", refused.id}, refused.days)
		if !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s at %d days: err = %v, want the whole batch refused", refused.id, refused.days, err)
		}
		if len(repository.deleted) != 0 || reconciler.calls != 0 {
			t.Fatalf("%s: deleted %v and applied %d times on a refused batch", refused.id, repository.deleted, reconciler.calls)
		}
	}
}

func TestDeleteUnusedDeletesTheTickedIdleListenersWithOneApply(t *testing.T) {
	t.Parallel()
	service, repository, reconciler := usageShape()
	deleted, err := service.DeleteUnused(context.Background(), []string{"old-idle"}, 30)
	if err != nil || len(deleted) != 1 || deleted[0].ListenerID != "old-idle" {
		t.Fatalf("deleted = %+v, %v", deleted, err)
	}
	if len(repository.deleted) != 1 || reconciler.calls != 1 {
		t.Fatalf("deleted %v, applied %d times", repository.deleted, reconciler.calls)
	}
	service, repository, _ = usageShape()
	if _, err := service.DeleteUnused(context.Background(), []string{"member-never", "young"}, 0); err != nil || len(repository.deleted) != 2 {
		t.Fatalf("never-used rows: deleted %v, %v", repository.deleted, err)
	}
	if _, err := service.DeleteUnused(context.Background(), nil, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an empty batch must be refused, got %v", err)
	}
}
