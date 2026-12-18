package clientprofile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// DefaultVergeDirectory is where Clash Verge Rev keeps its data on Linux,
// relative to the user's home.
const DefaultVergeDirectory = ".local/share/io.github.clash-verge-rev.clash-verge-rev"

const maxVergeFileBytes = 16 << 20

// VergeImport is a parsed Clash Verge Rev data directory. It is a plain
// value; the service decides how it lands in the store.
type VergeImport struct {
	Profiles    []VergeProfile
	Current     string
	Global      map[Kind]string
	Ports       *Ports
	SystemProxy *bool
	TUN         *bool
	Skipped     []string
}

// VergeProfile is one remote or local profile with its option chain.
type VergeProfile struct {
	UID               string
	Name              string
	Type              ProfileType
	URL               string
	Content           []byte
	AutoUpdateMinutes int
	UpdatedAt         time.Time
	Usage             *Usage
	Layers            map[Kind]string
	Selected          []Selection
}

// Selection is the member a select group had chosen.
type Selection struct {
	Group string
	Now   string
}

type vergeProfiles struct {
	Current string      `yaml:"current"`
	Items   []vergeItem `yaml:"items"`
}

type vergeItem struct {
	UID      string `yaml:"uid"`
	Type     string `yaml:"type"`
	Name     string `yaml:"name"`
	File     string `yaml:"file"`
	URL      string `yaml:"url"`
	Updated  int64  `yaml:"updated"`
	Selected []struct {
		Name string `yaml:"name"`
		Now  string `yaml:"now"`
	} `yaml:"selected"`
	Extra *struct {
		Upload   int64 `yaml:"upload"`
		Download int64 `yaml:"download"`
		Total    int64 `yaml:"total"`
		Expire   int64 `yaml:"expire"`
	} `yaml:"extra"`
	Option *struct {
		UpdateInterval int    `yaml:"update_interval"`
		Merge          string `yaml:"merge"`
		Script         string `yaml:"script"`
		Rules          string `yaml:"rules"`
		Proxies        string `yaml:"proxies"`
		Groups         string `yaml:"groups"`
	} `yaml:"option"`
}

type vergeSettings struct {
	MixedPort    *int  `yaml:"verge_mixed_port"`
	SocksPort    *int  `yaml:"verge_socks_port"`
	SocksEnabled *bool `yaml:"verge_socks_enabled"`
	HTTPPort     *int  `yaml:"verge_port"`
	HTTPEnabled  *bool `yaml:"verge_http_enabled"`
	SystemProxy  *bool `yaml:"enable_system_proxy"`
	TUNMode      *bool `yaml:"enable_tun_mode"`
}

// ParseVergeDirectory reads profiles.yaml, every file it references, and
// verge.yaml. A remote profile's content is the already downloaded
// profiles/<uid>.yaml, so the import works offline; its URL is kept for
// refresh. Items that cannot be imported are reported in Skipped by uid and
// reason, never by URL.
func ParseVergeDirectory(directory string) (VergeImport, error) {
	raw, err := readVergeFile(filepath.Join(directory, "profiles.yaml"))
	if err != nil {
		return VergeImport{}, fmt.Errorf("%w: read profiles.yaml: %v", ErrInvalid, err)
	}
	var index vergeProfiles
	if err := yaml.Unmarshal(raw, &index); err != nil {
		return VergeImport{}, fmt.Errorf("%w: parse profiles.yaml: %v", ErrInvalid, err)
	}
	profileDirectory := filepath.Join(directory, "profiles")
	items := make(map[string]vergeItem, len(index.Items))
	for _, item := range index.Items {
		items[item.UID] = item
	}
	result := VergeImport{Current: index.Current, Global: map[Kind]string{}}
	for _, global := range []struct {
		uid  string
		kind Kind
	}{{"Merge", KindMerge}, {"Script", KindScript}} {
		item, exists := items[global.uid]
		if !exists {
			continue
		}
		content, err := readVergeProfileFile(profileDirectory, item.File)
		if err != nil {
			result.Skipped = append(result.Skipped, fmt.Sprintf("global %s: %v", global.kind, err))
			continue
		}
		result.Global[global.kind] = string(content)
	}
	for _, item := range index.Items {
		if item.Type != string(ProfileRemote) && item.Type != string(ProfileLocal) {
			continue
		}
		profile, skipped := parseVergeProfile(item, items, profileDirectory)
		result.Skipped = append(result.Skipped, skipped...)
		if profile != nil {
			result.Profiles = append(result.Profiles, *profile)
		}
	}
	if raw, err := readVergeFile(filepath.Join(directory, "verge.yaml")); err == nil {
		var settings vergeSettings
		if err := yaml.Unmarshal(raw, &settings); err != nil {
			result.Skipped = append(result.Skipped, fmt.Sprintf("verge.yaml: %v", err))
		} else {
			result.applySettings(settings)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		result.Skipped = append(result.Skipped, fmt.Sprintf("verge.yaml: %v", err))
	}
	return result, nil
}

func parseVergeProfile(item vergeItem, items map[string]vergeItem, profileDirectory string) (*VergeProfile, []string) {
	skipped := make([]string, 0)
	content, err := readVergeProfileFile(profileDirectory, item.File)
	if err != nil {
		return nil, []string{fmt.Sprintf("profile %s: %v", item.UID, err)}
	}
	if _, err := ParseConfig(content); err != nil {
		return nil, []string{fmt.Sprintf("profile %s: %v", item.UID, err)}
	}
	name := strings.TrimSpace(item.Name)
	if name == "" {
		name = item.UID
	}
	profile := &VergeProfile{
		UID:     item.UID,
		Name:    name,
		Type:    ProfileType(item.Type),
		URL:     strings.TrimSpace(item.URL),
		Content: content,
		Layers:  map[Kind]string{},
	}
	if item.Updated > 0 {
		profile.UpdatedAt = time.Unix(item.Updated, 0).UTC()
	}
	if item.Extra != nil {
		usage := &Usage{Upload: item.Extra.Upload, Download: item.Extra.Download, Total: item.Extra.Total}
		if item.Extra.Expire > 0 {
			expire := time.Unix(item.Extra.Expire, 0).UTC()
			usage.Expire = &expire
		}
		profile.Usage = usage
	}
	for _, selected := range item.Selected {
		if strings.TrimSpace(selected.Name) == "" || strings.TrimSpace(selected.Now) == "" {
			continue
		}
		profile.Selected = append(profile.Selected, Selection{Group: selected.Name, Now: selected.Now})
	}
	if item.Option == nil {
		return profile, skipped
	}
	profile.AutoUpdateMinutes = item.Option.UpdateInterval
	chain := []struct {
		uid  string
		kind Kind
	}{
		{item.Option.Merge, KindMerge}, {item.Option.Rules, KindRules}, {item.Option.Proxies, KindProxies},
		{item.Option.Groups, KindGroups}, {item.Option.Script, KindScript},
	}
	for _, link := range chain {
		if strings.TrimSpace(link.uid) == "" {
			continue
		}
		layerItem, exists := items[link.uid]
		if !exists {
			skipped = append(skipped, fmt.Sprintf("profile %s %s layer %s: not in profiles.yaml", item.UID, link.kind, link.uid))
			continue
		}
		layer, err := readVergeProfileFile(profileDirectory, layerItem.File)
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("profile %s %s layer: %v", item.UID, link.kind, err))
			continue
		}
		profile.Layers[link.kind] = string(layer)
	}
	return profile, skipped
}

func (result *VergeImport) applySettings(settings vergeSettings) {
	ports := Ports{}
	if settings.MixedPort != nil {
		ports.Mixed = *settings.MixedPort
	}
	if settings.SocksPort != nil && (settings.SocksEnabled == nil || *settings.SocksEnabled) {
		ports.Socks = *settings.SocksPort
	}
	if settings.HTTPPort != nil && (settings.HTTPEnabled == nil || *settings.HTTPEnabled) {
		ports.HTTP = *settings.HTTPPort
	}
	if ports != (Ports{}) {
		result.Ports = &ports
	}
	result.SystemProxy = settings.SystemProxy
	result.TUN = settings.TUNMode
}

func readVergeProfileFile(profileDirectory, name string) ([]byte, error) {
	name = strings.TrimSpace(name)
	if name == "" || name != filepath.Base(name) || name == "." || name == ".." {
		return nil, fmt.Errorf("invalid file name %q", name)
	}
	return readVergeFile(filepath.Join(profileDirectory, name))
}

func readVergeFile(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxVergeFileBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > maxVergeFileBytes {
		return nil, fmt.Errorf("%s exceeds %d bytes", filepath.Base(path), maxVergeFileBytes)
	}
	return content, nil
}
