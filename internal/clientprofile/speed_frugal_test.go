package clientprofile

import (
	"context"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// 测速省流量: the sampler is off unless the owner turns it on, keeps to a monthly budget from the subscription
// quota, reads one destination for at most 2 MB per sample and counts every byte

func TestSpeedSamplerOffByDefault(t *testing.T) {
	service, _, _ := newTestService(t)
	settings, err := service.Settings(context.Background())
	if err != nil || settings.SpeedSample.Auto || settings.SpeedSample.MonthlyMB != 0 {
		t.Fatalf("default = %+v, %v", settings.SpeedSample, err)
	}
}

// TestSpeedSamplerLegacyDefaultReadsOff: an older document holding the old default (300 MB/day or no budget) is
// off; one whose budget the owner changed keeps its switch
func TestSpeedSamplerLegacyDefaultReadsOff(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		auto bool
	}{
		{`{"mode":"rule","speedSample":{"auto":true,"metered":false,"dailyMB":300}}`, false},
		{`{"mode":"rule","speedSample":{"auto":true}}`, false},
		{`{"mode":"rule"}`, false},
		{`{"mode":"rule","speedSample":{"auto":true,"dailyMB":50}}`, true},
		{`{"mode":"rule","speedSample":{"auto":true,"monthlyMB":0,"chosen":true}}`, true},
	} {
		service, _, database := newTestService(t)
		if err := database.SetMetadata(context.Background(), SettingsMetadataKey, tc.raw); err != nil {
			t.Fatal(err)
		}
		settings, err := service.Settings(context.Background())
		if err != nil || settings.SpeedSample.Auto != tc.auto || settings.SpeedSample.DailyMB != 0 {
			t.Fatalf("%s -> %+v, %v", tc.raw, settings.SpeedSample, err)
		}
	}
}

func TestSampleBudgetFromSubscriptionQuota(t *testing.T) {
	if got := sampleBudget(SpeedSampleSettings{}, "sub", 100_000_000_000); got.Bytes != 1_000_000_000 ||
		got.Source != SampleBudgetSubscription || got.Subscription != "sub" || got.QuotaBytes != 100_000_000_000 {
		t.Fatalf("100 GB quota = %+v", got)
	}
	if got := sampleBudget(SpeedSampleSettings{}, "sub", 0); got.Bytes != 500_000_000 || got.Source != SampleBudgetDefault {
		t.Fatalf("unknown quota = %+v", got)
	}
	if got := sampleBudget(SpeedSampleSettings{MonthlyMB: 200}, "sub", 100_000_000_000); got.Bytes != 200_000_000 ||
		got.Source != SampleBudgetSetting {
		t.Fatalf("owner budget = %+v", got)
	}
}

// TestSampleSpentCountsActiveSubscriptionThisMonth: without an owner budget, only this month's auto bytes of the
// active subscription count; manual tests and other subscriptions do not
func TestSampleSpentCountsActiveSubscriptionThisMonth(t *testing.T) {
	now := time.Date(2027, time.January, 20, 12, 0, 0, 0, time.Local)
	service, _, database := newTestService(t, WithClock(func() time.Time { return now }))
	service.speed = newSpeedSampler(database)
	ctx := context.Background()
	for _, spend := range []store.ClientSpeedSpend{
		{At: now.Add(-time.Hour), Source: SpeedSourceAuto, Node: "a", Subscription: "A", Bytes: 1_500_000},
		{At: now.Add(-2 * time.Hour), Source: SpeedSourceAuto, Node: "a", Subscription: "A", Bytes: 500_000},
		{At: now.AddDate(0, -1, 0), Source: SpeedSourceAuto, Node: "a", Subscription: "A", Bytes: 9_000_000},
		{At: now.Add(-time.Hour), Source: SpeedSourceAuto, Node: "b", Subscription: "B", Bytes: 7_000_000},
		{At: now.Add(-time.Hour), Source: SpeedSourceManual, Node: "a", Subscription: "A", Bytes: 3_000_000},
	} {
		if err := database.AddClientSpeedSpend(ctx, spend); err != nil {
			t.Fatal(err)
		}
	}
	budget, used, err := service.sampleSpent(ctx, SpeedSampleSettings{Auto: true}, "A")
	if err != nil || used != 2_000_000 || budget.Bytes != DefaultSpeedSampleMonthlyMB*1_000_000 {
		t.Fatalf("budget=%+v used=%d err=%v", budget, used, err)
	}
	if _, used, _ = service.sampleSpent(ctx, SpeedSampleSettings{Auto: true, MonthlyMB: 100}, "A"); used != 9_000_000 {
		t.Fatalf("owner budget counts every auto byte this month, got %d", used)
	}
	traffic, err := service.speedTraffic(ctx)
	if err != nil || traffic.MonthBytes != 12_000_000 || traffic.ManualMonthBytes != 3_000_000 || len(traffic.BySubscription) != 2 {
		t.Fatalf("traffic = %+v, %v", traffic, err)
	}
}

// TestSampleReadsOneDestinationWithinCap: a node that would serve 5 MB gives the sampler at most 2 MB from one
// non-video destination, and the spend is booked
func TestSampleReadsOneDestinationWithinCap(t *testing.T) {
	service, served := newSamplerService(t, 5_000_000)
	ctx := context.Background()
	service.sampleRound(ctx)
	history, err := service.SpeedHistory(ctx, "日本 01")
	if err != nil || len(history) != 1 || len(history[0].Destinations) != 1 || history[0].Destinations[0].Kind == SpeedKindVideo {
		t.Fatalf("history = %+v, %v", history, err)
	}
	status, err := service.SpeedSampler(ctx)
	// what the fake served includes what loopback socket buffers took and the client never read; count reads
	if err != nil || status.UsedMonthBytes <= LightMultiBytesPerDest || status.UsedMonthBytes > sampleMaxBytes+64<<10 ||
		served.Load() == 0 || status.Budget.Bytes != DefaultSpeedSampleMonthlyMB*1_000_000 {
		t.Fatalf("status = %+v, %v", status, err)
	}
}

// TestSampleCandidateSkipsNodeSampledRecently: a node the sampler spent bytes on within sampleNodeEvery is not
// picked again, even with no stored result (a cancelled sample)
func TestSampleCandidateSkipsNodeSampledRecently(t *testing.T) {
	service, _ := newSamplerService(t, 100_000)
	ctx := context.Background()
	if err := service.speed.store.AddClientSpeedSpend(ctx, store.ClientSpeedSpend{At: service.now(),
		Source: SpeedSourceAuto, Node: "日本 01", Bytes: 1000}); err != nil {
		t.Fatal(err)
	}
	if node, err := service.sampleCandidate(ctx); err != nil || node != "香港 01" {
		t.Fatalf("candidate = %q, %v", node, err)
	}
}
