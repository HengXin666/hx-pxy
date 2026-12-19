package adopt

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/instance"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

const subscriptionURL = "https://sub.example.invalid/api?token=secret-token"

// fixture writes a bundled-client data directory and a server data directory.
func fixture(t *testing.T) (string, string) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	from, into := filepath.Join(root, "hx-pxy-client"), filepath.Join(root, "rundata")
	for _, directory := range []string{from, into, filepath.Join(from, RuntimeDir)} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	box, err := secret.LoadOrCreate(filepath.Join(from, MasterKeyFile))
	if err != nil {
		t.Fatal(err)
	}
	source, err := store.Open(ctx, filepath.Join(from, DatabaseFile))
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := box.Seal([]byte(subscriptionURL), urlAD("p1"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	must(t, source.PutClientProfile(ctx, store.ClientProfileRecord{
		ID: "p1", Name: "良心云", Type: "remote", URLEncrypted: sealed, Content: []byte("proxies: []\n"),
		AutoUpdateMinutes: 60, VergeUID: "R1", CreatedAt: now, UpdatedAt: now,
	}))
	must(t, source.PutClientProfile(ctx, store.ClientProfileRecord{
		ID: "p2", Name: "local", Type: "local", Content: []byte("rules: []\n"), Position: 1, CreatedAt: now, UpdatedAt: now,
	}))
	must(t, source.PutClientEnhancement(ctx, store.ClientEnhancementRecord{Scope: clientprofile.ScopeGlobal, Kind: "rules", Content: "prepend: []\n", UpdatedAt: now}))
	must(t, source.PutClientEnhancement(ctx, store.ClientEnhancementRecord{Scope: "p1", Kind: "merge", Content: "dns: {}\n", UpdatedAt: now}))
	must(t, source.PutClientSelection(ctx, store.ClientSelectionRecord{ProfileID: "p1", GroupName: "节点选择", Now: "香港01"}))
	must(t, source.SetMetadata(ctx, clientprofile.SettingsMetadataKey, `{"activeProfile":"p1","mode":"rule","tun":true,"systemProxy":true,"ports":{"mixed":12333}}`))
	must(t, source.Close())
	must(t, os.WriteFile(filepath.Join(from, RuntimeDir, "geoip.dat"), []byte("geo"), 0o644))
	must(t, os.WriteFile(filepath.Join(from, "client-token"), []byte(strings.Repeat("a", 64)+"\n"), 0o600))

	if _, err := secret.LoadOrCreate(filepath.Join(into, MasterKeyFile)); err != nil {
		t.Fatal(err)
	}
	target, err := store.Open(ctx, filepath.Join(into, DatabaseFile))
	if err != nil {
		t.Fatal(err)
	}
	must(t, target.SetMetadata(ctx, "server_marker", "keep"))
	must(t, target.Close())
	return from, into
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// tree hashes every file below root.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	must(t, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		relative, _ := filepath.Rel(root, path)
		files[relative] = hex.EncodeToString(sum[:])
		return nil
	}))
	return files
}

func sameTree(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	if len(before) != len(after) {
		t.Fatalf("%s changed: %v -> %v", what, keys(before), keys(after))
	}
	for name, sum := range before {
		if after[name] != sum {
			t.Fatalf("%s: %s changed", what, name)
		}
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func TestAdoptDryRunThenImportThenIdempotent(t *testing.T) {
	ctx := context.Background()
	from, into := fixture(t)
	sourceBefore, targetBefore := tree(t, from), tree(t, into)

	dry, err := Run(ctx, Options{From: from, Into: TargetIn(into), DryRun: true})
	if err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if !dry.DryRun || len(dry.Profiles) != 2 || dry.Profiles[0].Action != Create || dry.Settings != Create ||
		dry.Enhancements.Create != 2 || dry.Selections.Create != 1 || len(dry.GeoData) != 1 {
		t.Fatalf("dry report = %+v", dry)
	}
	sameTree(t, "target after dry run", targetBefore, tree(t, into))
	sameTree(t, "source after dry run", sourceBefore, tree(t, from))

	report, err := Run(ctx, Options{From: from, Into: TargetIn(into)})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if report.ActiveProfile != "p1" || report.Profiles[1].Action != Create || report.Settings != Create {
		t.Fatalf("report = %+v", report)
	}
	sameTree(t, "source after import", sourceBefore, tree(t, from))

	target, err := store.Open(ctx, filepath.Join(into, DatabaseFile))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := target.GetClientProfile(ctx, "p1")
	must(t, err)
	targetKey, err := secret.LoadOrCreate(filepath.Join(into, MasterKeyFile))
	must(t, err)
	plain, err := targetKey.Open(profile.URLEncrypted, urlAD("p1"))
	if err != nil || string(plain) != subscriptionURL {
		t.Fatalf("URL not re-sealed with the target key: %q %v", plain, err)
	}
	sourceKey, err := secret.LoadOrCreate(filepath.Join(from, MasterKeyFile))
	must(t, err)
	if _, err := sourceKey.Open(profile.URLEncrypted, urlAD("p1")); err == nil {
		t.Fatal("the target still holds the source key's ciphertext")
	}
	if marker, err := target.GetMetadata(ctx, "server_marker"); err != nil || marker != "keep" {
		t.Fatalf("server state touched: %q %v", marker, err)
	}
	selections, err := target.ListClientSelections(ctx, "p1")
	if err != nil || len(selections) != 1 || selections[0].Now != "香港01" {
		t.Fatalf("selections = %+v %v", selections, err)
	}
	must(t, target.Close())
	if _, err := os.Stat(filepath.Join(into, RuntimeDir, "geoip.dat")); err != nil {
		t.Fatalf("geo data not seeded: %v", err)
	}
	if _, err := os.Stat(filepath.Join(into, "client-token")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the source's local token must not be copied")
	}

	again, err := Run(ctx, Options{From: from, Into: TargetIn(into)})
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range again.Profiles {
		if profile.Action != Unchanged {
			t.Fatalf("second run %s = %s", profile.ID, profile.Action)
		}
	}
	if again.Settings != Unchanged || again.Enhancements.Create+again.Enhancements.Update != 0 ||
		again.Selections.Create+again.Selections.Update != 0 || len(again.GeoData) != 0 {
		t.Fatalf("second run is not a no-op: %+v", again)
	}
}

func TestAdoptRefusesRunningDaemons(t *testing.T) {
	from, into := fixture(t)
	lock, err := instance.Acquire(from)
	must(t, err)
	if _, err := Run(context.Background(), Options{From: from, Into: TargetIn(into)}); !errors.Is(err, instance.ErrAlreadyRunning) {
		t.Fatalf("running source: %v", err)
	}
	must(t, lock.Close())
	must(t, os.Remove(filepath.Join(from, "control-plane.lock")))
	sourceBefore := tree(t, from)
	targetLock, err := instance.Acquire(into)
	must(t, err)
	defer targetLock.Close()
	if _, err := Run(context.Background(), Options{From: from, Into: TargetIn(into)}); !errors.Is(err, instance.ErrAlreadyRunning) {
		t.Fatalf("running target: %v", err)
	}
	// A dry run reads a copy, so a running target is fine.
	if _, err := Run(context.Background(), Options{From: from, Into: TargetIn(into), DryRun: true}); err != nil {
		t.Fatalf("dry run beside a running target: %v", err)
	}
	sameTree(t, "source", sourceBefore, tree(t, from))
}

func TestAdoptSkipsVergeUIDConflict(t *testing.T) {
	ctx := context.Background()
	from, into := fixture(t)
	target, err := store.Open(ctx, filepath.Join(into, DatabaseFile))
	must(t, err)
	now := time.Now()
	must(t, target.PutClientProfile(ctx, store.ClientProfileRecord{ID: "other", Name: "x", Type: "local", Content: []byte("{}"), VergeUID: "R1", CreatedAt: now, UpdatedAt: now}))
	must(t, target.Close())
	report, err := Run(ctx, Options{From: from, Into: TargetIn(into)})
	if err != nil {
		t.Fatal(err)
	}
	if report.Profiles[0].Action != Conflict || report.ActiveProfile != "" {
		t.Fatalf("report = %+v", report)
	}
	if report.Selections.Create != 0 {
		t.Fatal("selections of a skipped profile must not be imported")
	}
}

func TestAdoptRejectsBadPaths(t *testing.T) {
	from, _ := fixture(t)
	for name, options := range map[string]Options{
		"same":      {From: from, Into: TargetIn(from)},
		"no source": {From: t.TempDir(), Into: TargetIn(t.TempDir())},
		"empty":     {},
	} {
		if _, err := Run(context.Background(), options); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}
