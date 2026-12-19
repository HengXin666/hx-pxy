package clientprofile

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestParseTUNBypassCanonicalizes(t *testing.T) {
	got, err := ParseTUNBypass(TUNBypass{
		Domains: []string{" WeType.Weixin.QQ.com ", "+.qq.com", "*.qq.com", "wetype.weixin.qq.com."},
		CIDRs:   []string{"10.1.2.3/8", "10.0.0.0/8", "2001:db8::1/32"},
		UIDs:    []int{1000, 0, 1000},
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"qq.com", "wetype.weixin.qq.com"}; !slices.Equal(got.Domains, want) {
		t.Fatalf("domains = %v, want %v", got.Domains, want)
	}
	if want := []string{"10.0.0.0/8", "2001:db8::/32"}; !slices.Equal(got.CIDRs, want) {
		t.Fatalf("cidrs = %v, want %v", got.CIDRs, want)
	}
	if want := []int{0, 1000}; !slices.Equal(got.UIDs, want) {
		t.Fatalf("uids = %v, want %v", got.UIDs, want)
	}
	empty, err := ParseTUNBypass(TUNBypass{})
	if err != nil || empty.Domains == nil || empty.CIDRs == nil || empty.UIDs == nil {
		t.Fatalf("empty = %#v, %v; want empty non-nil lists", empty, err)
	}
}

func TestParseTUNBypassRejects(t *testing.T) {
	for name, raw := range map[string]TUNBypass{
		"comma in domain":  {Domains: []string{"a.com,DIRECT"}},
		"empty domain":     {Domains: []string{"+."}},
		"label dash":       {Domains: []string{"-a.com"}},
		"space in domain":  {Domains: []string{"a b.com"}},
		"bad cidr":         {CIDRs: []string{"10.0.0.0/33"}},
		"bare ip":          {CIDRs: []string{"10.0.0.1"}},
		"negative uid":     {UIDs: []int{-1}},
		"uid out of range": {UIDs: []int{1 << 32}},
		"too many domains": {Domains: make([]string, MaxTUNBypassDomains+1)},
	} {
		if _, err := ParseTUNBypass(raw); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}
}

func TestSetTUNBypassPersistsAndReachesTheDocument(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	if err := service.SetTUNBypass(ctx, TUNBypass{Domains: []string{"WeType.weixin.qq.com"}, UIDs: []int{1001}}, nil); err != nil {
		t.Fatal(err)
	}
	status, err := service.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(status.TUNBypass.Domains, []string{"wetype.weixin.qq.com"}) || !slices.Equal(status.TUNBypass.UIDs, []int{1001}) ||
		status.TUNBypass.CIDRs == nil {
		t.Fatalf("status bypass = %#v", status.TUNBypass)
	}
	if len(dataplane.applied) == 0 {
		t.Fatal("the change was not applied")
	}
	if last := dataplane.applied[len(dataplane.applied)-1]; !slices.Equal(last.TUNBypass.Domains, []string{"wetype.weixin.qq.com"}) {
		t.Fatalf("applied document bypass = %#v", last.TUNBypass)
	}
	stale := service.Revision() - 1
	if err := service.SetTUNBypass(ctx, TUNBypass{}, &stale); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale revision: %v, want conflict", err)
	}
	if err := service.SetTUNBypass(ctx, TUNBypass{Domains: []string{"bad,domain"}}, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("invalid domain: %v", err)
	}
	if settings, _ := service.Settings(ctx); !slices.Equal(settings.TUNBypass.Domains, []string{"wetype.weixin.qq.com"}) {
		t.Fatalf("a refused change was saved: %#v", settings.TUNBypass)
	}
}

func TestStatusReportsBypassReason(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.tun = TUNAvailability{Available: true, BypassReason: TUNReasonNoCapability}
	status, err := service.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if status.TUN.BypassReason != TUNReasonNoCapability {
		t.Fatalf("bypass reason = %q", status.TUN.BypassReason)
	}
}
