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
