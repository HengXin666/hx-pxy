package main

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/checkup"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/subscription"
)

type fakeCheckupProfiles struct {
	list      clientprofile.ProfileList
	activated []string
	refreshed []string
	failing   map[string]bool
}

func (f *fakeCheckupProfiles) ListProfiles(context.Context) (clientprofile.ProfileList, error) {
	return f.list, nil
}

func (f *fakeCheckupProfiles) ActivateProfile(_ context.Context, id string, _ *uint64) error {
	f.activated = append(f.activated, id)
	return nil
}

func (f *fakeCheckupProfiles) RefreshProfile(_ context.Context, id string, _ *uint64) (clientprofile.ProfileView, error) {
	f.refreshed = append(f.refreshed, id)
	if f.failing[id] {
		return clientprofile.ProfileView{}, errors.New("http 403")
	}
	return clientprofile.ProfileView{ID: id}, nil
}

type fakeCheckupSources struct {
	items     []subscription.Subscription
	refreshed []string
}

func (f *fakeCheckupSources) List(context.Context, int, int) ([]subscription.Subscription, error) {
	return f.items, nil
}

func (f *fakeCheckupSources) Refresh(_ context.Context, id string) (subscription.RefreshResult, error) {
	f.refreshed = append(f.refreshed, id)
	return subscription.RefreshResult{}, nil
}

func TestCheckupRepairsRegistered(t *testing.T) {
	registry := checkup.NewRegistry()
	registerCheckupRepairs(registry, &fakeCheckupProfiles{}, &fakeCheckupSources{}, false)
	if got := registry.Actions(); !slices.Equal(got, []string{checkup.ActionApplyConfig, checkup.ActionRefreshSources}) {
		t.Fatalf("without envfix: %v", got)
	}
	registry = checkup.NewRegistry()
	registerCheckupRepairs(registry, &fakeCheckupProfiles{}, &fakeCheckupSources{}, true)
	if !registry.Has(checkup.ActionOpenEnvFix) || len(registry.Actions()) != 3 {
		t.Fatalf("with envfix: %v", registry.Actions())
	}
}

func TestReapplyActiveProfile(t *testing.T) {
	profiles := &fakeCheckupProfiles{list: clientprofile.ProfileList{Active: "p_1"}}
	if err := reapplyActiveProfile(context.Background(), profiles); err != nil || !slices.Equal(profiles.activated, []string{"p_1"}) {
		t.Fatalf("reapply: %v %v", err, profiles.activated)
	}
	if err := reapplyActiveProfile(context.Background(), &fakeCheckupProfiles{}); err == nil {
		t.Fatal("no active profile: want an error")
	}
}

func TestRefreshFailingSourcesOnlyTouchesFailures(t *testing.T) {
	profiles := &fakeCheckupProfiles{
		list: clientprofile.ProfileList{Items: []clientprofile.ProfileView{
			{ID: "p_ok", Type: "remote"},
			{ID: "p_bad", Name: "主力", Type: "remote", LastError: "http 403"},
			{ID: "p_local", Type: "local", LastError: "x"},
		}},
		failing: map[string]bool{"p_bad": true},
	}
	failure := &subscription.Failure{Code: "http_403"}
	sources := &fakeCheckupSources{items: []subscription.Subscription{
		{ID: "s_ok", Enabled: true},
		{ID: "s_bad", Enabled: true, LastFailure: failure, ConsecutiveFailures: 2},
		{ID: "s_off", Enabled: false, LastFailure: failure, ConsecutiveFailures: 1},
	}}
	err := refreshFailingSources(context.Background(), profiles, sources)
	if !slices.Equal(profiles.refreshed, []string{"p_bad"}) || !slices.Equal(sources.refreshed, []string{"s_bad"}) {
		t.Fatalf("refreshed profiles %v, sources %v", profiles.refreshed, sources.refreshed)
	}
	if err == nil || err.Error() != "主力: http 403" {
		t.Fatalf("err = %v", err)
	}
}
