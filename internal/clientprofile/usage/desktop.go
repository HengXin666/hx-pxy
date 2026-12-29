package usage

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	desktopRescan   = 10 * time.Minute
	desktopMaxFiles = 4096
	desktopMaxBytes = 64 << 10
)

type desktopApp struct{ name, icon string }

// DesktopApps names processes from the XDG .desktop files: Exec, TryExec and StartupWMClass map an executable
// to the entry's (localized) Name and Icon. The index is built on first use and at most every desktopRescan.
type DesktopApps struct {
	dirs []string
	now  func() time.Time

	mu      sync.Mutex
	builtAt time.Time
	byExec  map[string]desktopApp
}

// NewDesktopApps reads the applications directories of XDG_DATA_HOME and XDG_DATA_DIRS.
func NewDesktopApps() *DesktopApps {
	return &DesktopApps{dirs: applicationDirs(), now: time.Now}
}

func applicationDirs() []string {
	home := os.Getenv("XDG_DATA_HOME")
	if home == "" {
		if user, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(user, ".local", "share")
		}
	}
	data := os.Getenv("XDG_DATA_DIRS")
	if data == "" {
		data = "/usr/local/share:/usr/share"
	}
	roots := append([]string{home}, strings.Split(data, ":")...)
	roots = append(roots, "/var/lib/flatpak/exports/share")
	dirs := make([]string, 0, len(roots))
	for _, root := range roots {
		if root != "" {
			dirs = append(dirs, filepath.Join(root, "applications"))
		}
	}
	return dirs
}

func (d *DesktopApps) Lookup(path, process string) (string, string, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.byExec == nil || d.now().Sub(d.builtAt) > desktopRescan {
		d.byExec, d.builtAt = scanDesktopFiles(d.dirs), d.now()
	}
	for _, key := range []string{path, filepath.Base(path), process, strings.ToLower(process)} {
		if key == "" || key == "." {
			continue
		}
		if app, ok := d.byExec[key]; ok {
			return app.name, app.icon, true
		}
	}
	return "", "", false
}

func scanDesktopFiles(dirs []string) map[string]desktopApp {
	index := map[string]desktopApp{}
	seen := 0
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if seen >= desktopMaxFiles {
				return index
			}
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".desktop") {
				continue
			}
			seen++
			file, err := os.Open(filepath.Join(dir, entry.Name()))
			if err != nil {
				continue
			}
			app, keys := parseDesktopEntry(io.LimitReader(file, desktopMaxBytes))
			file.Close()
			if app.name == "" {
				continue
			}
			keys = append(keys, strings.TrimSuffix(entry.Name(), ".desktop"))
			for _, key := range keys {
				if _, taken := index[key]; !taken && key != "" {
					index[key] = app
				}
			}
		}
	}
	return index
}

// parseDesktopEntry reads the [Desktop Entry] group: the Chinese Name when there is one, the Icon, and the
// executables it launches (full path and basename of Exec and TryExec, the lowercased StartupWMClass).
func parseDesktopEntry(reader io.Reader) (desktopApp, []string) {
	var app desktopApp
	var keys []string
	localized := ""
	inEntry, hidden := false, false
	scanner := bufio.NewScanner(reader)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			inEntry = line == "[Desktop Entry]"
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !inEntry || !found {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch key {
		case "Name":
			app.name = value
		case "Name[zh_CN]":
			localized = value
		case "Icon":
			app.icon = value
		case "NoDisplay", "Hidden":
			hidden = hidden || value == "true"
		case "Exec", "TryExec":
			if exec := execBinary(value); exec != "" {
				keys = append(keys, exec, filepath.Base(exec))
			}
		case "StartupWMClass":
			keys = append(keys, strings.ToLower(value))
		}
	}
	if localized != "" {
		app.name = localized
	}
	if hidden {
		return desktopApp{}, nil
	}
	return app, keys
}

// execBinary is the program an Exec line runs, skipping env assignments and the flatpak/env launchers.
func execBinary(exec string) string {
	for _, field := range strings.Fields(exec) {
		field = strings.Trim(field, `"'`)
		switch {
		case field == "env" || strings.Contains(field, "=") || strings.HasPrefix(field, "%"):
			continue
		case strings.HasPrefix(field, "-"):
			continue
		}
		if filepath.Base(field) == "flatpak" {
			return "" // a flatpak app is found by StartupWMClass or its file name, not by the launcher
		}
		return field
	}
	return ""
}
