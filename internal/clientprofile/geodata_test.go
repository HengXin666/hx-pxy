package clientprofile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSeedGeoDataCopiesMissingAndKeepsExisting(t *testing.T) {
	source, target := t.TempDir(), t.TempDir()
	for _, name := range []string{"Country.mmdb", "geosite.dat"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte("from-verge"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(target, "geosite.dat"), []byte("already-here"), 0o644); err != nil {
		t.Fatal(err)
	}
	copied, err := seedGeoData(source, target)
	if err != nil {
		t.Fatal(err)
	}
	if len(copied) != 1 || copied[0] != "Country.mmdb" {
		t.Fatalf("copied = %v, want [Country.mmdb]", copied)
	}
	kept, _ := os.ReadFile(filepath.Join(target, "geosite.dat"))
	if string(kept) != "already-here" {
		t.Fatalf("existing geosite.dat overwritten: %q", kept)
	}
	if _, err := os.Stat(filepath.Join(target, "geoip.dat")); !os.IsNotExist(err) {
		t.Fatalf("geoip.dat should stay absent, stat err = %v", err)
	}
}

// TestSeedBundledGeoData: a packaged hx-pxyd seeds the runtime directory from
// <exe>/../share/hx-pxy/geo; files already there (updated by Mihomo's
// geo-auto-update) are kept.
func TestSeedBundledGeoData(t *testing.T) {
	root, runtime := t.TempDir(), t.TempDir()
	executable := filepath.Join(root, "usr", "bin", "hx-pxyd")
	bundle := filepath.Join(root, "usr", "share", "hx-pxy", "geo")
	if err := os.MkdirAll(bundle, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(executable), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(executable, []byte("#!"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range GeoDataFiles {
		if err := os.WriteFile(filepath.Join(bundle, name), []byte("bundled "+name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(runtime, "geosite.dat"), []byte("updated"), 0o644); err != nil {
		t.Fatal(err)
	}
	copied, err := SeedBundledGeoData(executable, runtime)
	if err != nil {
		t.Fatal(err)
	}
	if len(copied) != len(GeoDataFiles)-1 {
		t.Fatalf("copied = %v, want every file but geosite.dat", copied)
	}
	for _, name := range GeoDataFiles {
		contents, err := os.ReadFile(filepath.Join(runtime, name))
		if err != nil {
			t.Fatalf("%s missing after seeding: %v", name, err)
		}
		want := "bundled " + name
		if name == "geosite.dat" {
			want = "updated"
		}
		if string(contents) != want {
			t.Fatalf("%s = %q, want %q", name, contents, want)
		}
	}
	// A second start copies nothing.
	if again, err := SeedBundledGeoData(executable, runtime); err != nil || len(again) != 0 {
		t.Fatalf("second seed copied %v, %v", again, err)
	}
	// A plain build has no bundle and seeds nothing.
	if none, err := SeedBundledGeoData(filepath.Join(t.TempDir(), "hx-pxyd"), t.TempDir()); err != nil || len(none) != 0 {
		t.Fatalf("plain build seeded %v, %v", none, err)
	}
}
