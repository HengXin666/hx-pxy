package clientprofile

import (
	"os"
	"path/filepath"
)

// bundledGeoDataPath is where a packaged build (the AppImage) ships the geo
// databases, relative to the directory holding the hx-pxyd executable.
var bundledGeoDataPath = filepath.Join("..", "share", "hx-pxy", "geo")

// BundledGeoDataDirectory is the geo directory a packaged hx-pxyd at
// executable ships with, or "" when there is none (a plain build).
func BundledGeoDataDirectory(executable string) string {
	if executable == "" {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(executable); err == nil {
		executable = resolved
	}
	directory := filepath.Join(filepath.Dir(executable), bundledGeoDataPath)
	if info, err := os.Stat(directory); err != nil || !info.IsDir() {
		return ""
	}
	return directory
}

/*
AppImage 内置 geo 数据库, 守护进程启动时把缺的补进 Mihomo 运行目录 (#51 R6)
.agents/notes/implemented/bug-fix/2026-12-20-bundled-geo-data.md
*/
func SeedBundledGeoData(executable, runtimeDirectory string) ([]string, error) {
	return seedGeoData(BundledGeoDataDirectory(executable), runtimeDirectory)
}
