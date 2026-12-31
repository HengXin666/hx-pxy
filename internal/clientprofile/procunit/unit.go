// Package procunit names the process behind a local connection: its source address -> the socket in
// /proc/net/{tcp,udp}{,6} -> the pid holding it -> the systemd unit in /proc/<pid>/cgroup, so the usage page can
// say "webx 服务 hark2api" instead of "python3".
package procunit

import (
	"regexp"
	"strings"
)

// Owner is who holds a local socket. Service is the HX-webx service or launcher app the unit belongs to;
// Desktop the .desktop id of an app started from the menu; Container a Docker container's short id; Unit the
// systemd unit or scope with its per-run suffix removed, empty for generic ones (a login session, the user
// manager). Unit and Raw are for the call chain: Raw is the unit exactly as the cgroup names it.
type Owner struct {
	PID       int    `json:"pid"`
	Process   string `json:"process,omitempty"`
	Unit      string `json:"unit,omitempty"`
	Raw       string `json:"raw_unit,omitempty"`
	Service   string `json:"service,omitempty"`
	Desktop   string `json:"desktop,omitempty"`
	Container string `json:"container,omitempty"`
}

var (
	// HX-webx launcher contract (HX-Home wiki/shared/launcher-units.md): panel services were
	// hxwebx-<name>-<time>.scope and move to hx-app-svc-<slug>[-<6 hex>].service; launcher apps are
	// hx-app-<id>.service. Menu launches are app-<desktopId>@<hex>.service or app-<desktopId>-<n>.scope.
	webxScope    = regexp.MustCompile(`^hxwebx-(.+)-[0-9]+\.scope$`)
	webxService  = regexp.MustCompile(`^hx-app-svc-(.+?)(-[0-9a-f]{6})?\.service$`)
	launcherApp  = regexp.MustCompile(`^hx-app-([a-z0-9][a-z0-9.-]*)\.service$`)
	menuService  = regexp.MustCompile(`^app-(.+)@[0-9a-f]+\.service$`)
	menuScope    = regexp.MustCompile(`^app-(.+)-[0-9]+\.scope$`)
	dockerScope  = regexp.MustCompile(`^docker-([0-9a-f]{12})[0-9a-f]*\.scope$`)
	genericUnits = regexp.MustCompile(`^(init\.scope|session-.*\.scope|run-.*\.scope|user@[0-9]+\.service|user-runtime-dir@.*|.*\.slice)$`)
)

// FromCgroup reads /proc/<pid>/cgroup (cgroup v2 "0::/path", or v1 lines whose path names a unit) into the
// unit fields of an Owner.
/*
进程按 cgroup 归到 systemd unit: webx 服务名 > unit > 进程名
.agents/notes/implemented/feature/2027-01-01-listener-used-by.md
*/
func FromCgroup(content string) Owner {
	path := ""
	for _, line := range strings.Split(content, "\n") {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		if parts[0] == "0" && parts[1] == "" {
			path = parts[2]
			break
		}
		if path == "" && strings.Contains(parts[1], "name=systemd") {
			path = parts[2]
		}
	}
	var owner Owner
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for index := len(segments) - 1; index >= 0; index-- {
		segment := segments[index]
		if !strings.HasSuffix(segment, ".service") && !strings.HasSuffix(segment, ".scope") {
			continue
		}
		if genericUnits.MatchString(segment) {
			continue
		}
		owner.Raw = segment
		break
	}
	unit := owner.Raw
	switch {
	case unit == "":
	case webxScope.MatchString(unit):
		owner.Service = webxScope.FindStringSubmatch(unit)[1]
		owner.Unit = "hxwebx-" + owner.Service + ".scope"
	case webxService.MatchString(unit):
		owner.Service = webxService.FindStringSubmatch(unit)[1]
		owner.Unit = unit
	case launcherApp.MatchString(unit):
		owner.Service = launcherApp.FindStringSubmatch(unit)[1]
		owner.Unit = unit
	case menuService.MatchString(unit):
		owner.Desktop = menuService.FindStringSubmatch(unit)[1]
		owner.Unit = "app-" + owner.Desktop + ".service"
	case menuScope.MatchString(unit):
		owner.Desktop = menuScope.FindStringSubmatch(unit)[1]
		owner.Unit = "app-" + owner.Desktop + ".scope"
	case dockerScope.MatchString(unit):
		owner.Container = dockerScope.FindStringSubmatch(unit)[1]
		owner.Unit = "docker-" + owner.Container + ".scope"
	default:
		owner.Unit = unit
	}
	return owner
}
