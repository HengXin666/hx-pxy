package clientprofile

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// GeoDataFiles are the geo databases Mihomo loads from its home directory.
// Without them `mihomo -t` tries to download them at validation time, which
// fails on hosts where the download itself needs the proxy being configured.
var GeoDataFiles = []string{"Country.mmdb", "geoip.dat", "geosite.dat", "ASN.mmdb"}

// WithGeoDataDirectory names the Mihomo home directory that imports seed
// geo databases into.
func WithGeoDataDirectory(directory string) Option {
	return func(s *Service) { s.geoDataDirectory = directory }
}

// SeedGeoData is seedGeoData for hx-pxyd adopt (internal/adopt).
func SeedGeoData(source, target string) ([]string, error) { return seedGeoData(source, target) }

// seedGeoData copies each geo database the source has and the target lacks;
// existing files are never overwritten. It returns the names copied.
func seedGeoData(source, target string) ([]string, error) {
	if source == "" || target == "" {
		return nil, nil
	}
	if err := os.MkdirAll(target, 0o755); err != nil {
		return nil, err
	}
	var copied []string
	for _, name := range GeoDataFiles {
		destination := filepath.Join(target, name)
		if _, err := os.Stat(destination); err == nil {
			continue
		}
		done, err := copyRegularFile(filepath.Join(source, name), destination)
		if err != nil {
			return copied, err
		}
		if done {
			copied = append(copied, name)
		}
	}
	return copied, nil
}

func copyRegularFile(source, destination string) (bool, error) {
	input, err := os.Open(source)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer input.Close()
	temporary := destination + ".tmp"
	output, err := os.OpenFile(temporary, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return false, err
	}
	if _, err := io.Copy(output, input); err != nil {
		output.Close()
		os.Remove(temporary)
		return false, err
	}
	if err := output.Close(); err != nil {
		os.Remove(temporary)
		return false, err
	}
	return true, os.Rename(temporary, destination)
}
