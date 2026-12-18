package clientprofile

import (
	"context"
	"errors"
	"testing"
)

func createLocal(t *testing.T, service *Service, name, content string) ProfileView {
	t.Helper()
	view, err := service.CreateProfile(context.Background(), CreateProfileRequest{Name: name, Type: "local", Content: content}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return view
}

func TestActivateRollsBackWhenApplyFails(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	first := createLocal(t, service, "a", "rules: [MATCH,DIRECT]\n")
	second := createLocal(t, service, "b", "rules: [MATCH,DIRECT]\n")
	if err := service.ActivateProfile(ctx, first.ID, nil); err != nil {
		t.Fatal(err)
	}
	revision := service.Revision()
	dataplane.applyErr = errors.New("mihomo refused")
	err := service.ActivateProfile(ctx, second.ID, nil)
	var compileErr *CompileError
	if !errors.As(err, &compileErr) || compileErr.Code != "compile_failed" {
		t.Fatalf("err = %v, want compile_failed", err)
	}
	settings, _ := service.Settings(ctx)
	if settings.ActiveProfile != first.ID || service.Revision() != revision {
		t.Fatalf("active = %s revision %d -> %d; the failed switch must leave everything as it was", settings.ActiveProfile, revision, service.Revision())
	}
}

func TestMissingBinaryKeepsTheChange(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	dataplane.applyErr = ErrDataplaneUnavailable
	if err := service.SetMode(context.Background(), ModeDirect, nil); err != nil {
		t.Fatal(err)
	}
	if settings, _ := service.Settings(context.Background()); settings.Mode != ModeDirect {
		t.Fatalf("mode = %s", settings.Mode)
	}
}

func TestSaveEnhancementValidatesBeforeSaving(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	profile := createLocal(t, service, "a", "rules: [MATCH,DIRECT]\n")
	if err := service.ActivateProfile(ctx, profile.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveEnhancement(ctx, profile.ID, KindScript, "function main(c){ return c }", nil); err != nil {
		t.Fatal(err)
	}
	broken := "function main(c){ throw new Error('x') }"
	if err := service.SaveEnhancement(ctx, profile.ID, KindScript, broken, nil); err == nil {
		t.Fatal("a throwing script was accepted")
	}
	dataplane.validate = func(Document) error { return NameConflict(errors.New("dup")) }
	err := service.SaveEnhancement(ctx, ScopeGlobal, KindMerge, "log-level: debug\n", nil)
	var compileErr *CompileError
	if !errors.As(err, &compileErr) || compileErr.Code != "name_conflict" {
		t.Fatalf("err = %v, want name_conflict", err)
	}
	if layer, _ := service.Enhancement(ctx, ScopeGlobal, KindMerge); layer != "" {
		t.Fatalf("refused global layer was saved: %q", layer)
	}
	if layer, _ := service.Enhancement(ctx, profile.ID, KindScript); layer != "function main(c){ return c }" {
		t.Fatalf("script layer = %q", layer)
	}
	if err := service.SaveEnhancement(ctx, ScopeGlobal, KindRules, "prepend: []", nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("global rules layer: %v, want invalid", err)
	}
}

func TestRevisionAndProfileRules(t *testing.T) {
	service, _, _ := newTestService(t)
	ctx := context.Background()
	stale := uint64(5)
	if _, err := service.CreateProfile(ctx, CreateProfileRequest{Name: "x", Type: "local"}, &stale); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("err = %v, want revision conflict", err)
	}
	view := createLocal(t, service, "x", "")
	if err := service.ActivateProfile(ctx, view.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteProfile(ctx, view.ID, nil); !errors.Is(err, ErrProfileActive) {
		t.Fatalf("delete active: %v", err)
	}
	if _, err := service.RefreshProfile(ctx, view.ID, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("refresh local: %v", err)
	}
}

func TestSelectionIsRememberedPerProfile(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	content := "proxies: []\nproxy-groups:\n  - {name: 选择, type: select, proxies: [DIRECT, REJECT]}\nrules: [MATCH,选择]\n"
	first := createLocal(t, service, "a", content)
	second := createLocal(t, service, "b", content)
	if err := service.ActivateProfile(ctx, first.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SelectGroup(ctx, "选择", "REJECT", nil); err != nil {
		t.Fatal(err)
	}
	if err := service.ActivateProfile(ctx, second.ID, nil); err != nil {
		t.Fatal(err)
	}
	dataplane.selections["选择"] = "DIRECT"
	if err := service.ActivateProfile(ctx, first.ID, nil); err != nil {
		t.Fatal(err)
	}
	if dataplane.selections["选择"] != "REJECT" {
		t.Fatalf("selection after switching back = %q, want REJECT", dataplane.selections["选择"])
	}
}
