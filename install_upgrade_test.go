package hxpxy

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/store"
)

// upgradeHarness runs install.sh's install_or_upgrade unprivileged: every path
// is under a temp root (HX_INSTALL_ROOT, HX_DATA_DIR, HX_UNIT_DIR, ...), and
// systemctl / curl / chown / install are stubs on PATH. The systemctl stub
// appends each call to calls.log; curl's /health/ready fails while current
// points at the version named by HX_TEST_FAIL_VERSION.
type upgradeHarness struct {
	root, stubs, log, web string
	env                   []string
}

func newUpgradeHarness(t *testing.T) *upgradeHarness {
	t.Helper()
	root := t.TempDir()
	h := &upgradeHarness{root: root, stubs: filepath.Join(root, "stubs"), log: filepath.Join(root, "calls.log"), web: filepath.Join(root, "web")}
	for _, dir := range []string{h.stubs, h.web} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(h.web, "index.html"), []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	realInstall, err := exec.LookPath("install")
	if err != nil {
		t.Skip("coreutils install is not available")
	}
	stubs := map[string]string{
		"systemctl": `echo "$*" >>"${HX_TEST_LOG}"
case "$1" in
  restart|start) [ -z "${HX_TEST_ON_START:-}" ] || "${HX_TEST_ON_START}" "$@" ;;
esac
exit 0`,
		"curl": `case "$(readlink -f "${HX_INSTALL_ROOT}/current")" in
  */"${HX_TEST_FAIL_VERSION:-none}") exit 22 ;;
esac
exit 0`,
		"chown": `exit 0`,
		"install": `args=()
while [ $# -gt 0 ]; do case "$1" in -o|-g) shift 2 ;; *) args+=("$1"); shift ;; esac; done
exec ` + realInstall + ` "${args[@]}"`,
	}
	for name, body := range stubs {
		if err := os.WriteFile(filepath.Join(h.stubs, name), []byte("#!/usr/bin/env bash\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h.env = append(os.Environ(),
		"PATH="+h.stubs+":"+os.Getenv("PATH"),
		"HX_TEST_LOG="+h.log,
		"HX_INSTALL_ROOT="+filepath.Join(root, "lib"),
		"HX_INSTALLER_PATH="+filepath.Join(root, "sbin", "hx-pxy-install"),
		"HX_CONFIG_DIR="+filepath.Join(root, "etc"),
		"HX_DATA_DIR="+filepath.Join(root, "data"),
		"HX_LOG_DIR="+filepath.Join(root, "log"),
		"HX_UNIT_DIR="+filepath.Join(root, "systemd", "system"),
		"HX_READY_TIMEOUT_SECONDS=2",
		"HX_UPGRADE_OBSERVE_SECONDS=1",
	)
	return h
}

// writeBinary writes an executable shell script under the harness root.
func (h *upgradeHarness) writeBinary(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(h.root, "bin-"+name)
	if err := os.WriteFile(path, []byte("#!/usr/bin/env bash\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// upgrade installs version from the given binaries and returns the installer
// output and the systemctl calls this run made.
func (h *upgradeHarness) upgrade(t *testing.T, version, backend, mihomo string, extraEnv ...string) (string, []string, error) {
	t.Helper()
	_ = os.Remove(h.log)
	script := `source ./install.sh
require_root() { :; }; load_os_release() { :; }; check_platform() { :; }; adopt_legacy_installation() { :; }
ensure_account_and_directories() { mkdir -p "${INSTALL_ROOT}/versions" "${DATA_DIR}/runtime" "${DATA_DIR}/state" "${UNIT_DIR}" "$(dirname "${INSTALLER_PATH}")"; }
parse_arguments upgrade --version "$1" --binary "$2" --mihomo "$3" --web-dir "$4"
install_or_upgrade`
	command := exec.Command("bash", "-c", script, "install", version, backend, mihomo, h.web)
	command.Env = append(append([]string{}, h.env...), extraEnv...)
	done := make(chan struct{})
	var output []byte
	var err error
	go func() { output, err = command.CombinedOutput(); close(done) }()
	select {
	case <-done:
	case <-time.After(90 * time.Second):
		_ = command.Process.Kill()
		<-done
		t.Fatalf("installer did not finish within 90s:\n%s", output)
	}
	calls, _ := os.ReadFile(h.log)
	return string(output), strings.Split(strings.TrimSpace(string(calls)), "\n"), err
}

func hasCall(calls []string, want string) bool {
	for _, call := range calls {
		if call == want {
			return true
		}
	}
	return false
}

// TestUpgradeKeepsUnchangedDataPlaneRunning: an upgrade whose Mihomo binary and
// data-plane unit are byte-identical only `start`s the data plane (a no-op for
// a running unit) instead of restarting it; the control plane is restarted.
// A changed Mihomo is restarted.
func TestUpgradeKeepsUnchangedDataPlaneRunning(t *testing.T) {
	t.Parallel()
	h := newUpgradeHarness(t)
	mihomo := h.writeBinary(t, "mihomo", "exit 0")
	backendV1 := h.writeBinary(t, "hxpxyd-v1", "# v1\nexit 0")
	backendV2 := h.writeBinary(t, "hxpxyd-v2", "# v2\nexit 0")
	if output, calls, err := h.upgrade(t, "v1", backendV1, mihomo); err != nil {
		t.Fatalf("first install failed: %v\n%s\n%v", err, output, calls)
	} else if !hasCall(calls, "restart hx-pxy-dataplane.service") {
		t.Fatalf("a first install must restart the data plane: %v", calls)
	}

	output, calls, err := h.upgrade(t, "v2", backendV2, mihomo)
	if err != nil {
		t.Fatalf("upgrade failed: %v\n%s", err, output)
	}
	if hasCall(calls, "restart hx-pxy-dataplane.service") || !hasCall(calls, "start hx-pxy-dataplane.service") {
		t.Fatalf("unchanged Mihomo was restarted (every user connection drops): %v", calls)
	}
	if !hasCall(calls, "restart hx-pxy-terminal.service") {
		t.Fatalf("a changed hx-pxyd must restart the terminal helper: %v", calls)
	}
	if !hasCall(calls, "restart hx-pxy.service") {
		t.Fatalf("the control plane must always be restarted: %v", calls)
	}

	output, calls, err = h.upgrade(t, "v3", backendV2, h.writeBinary(t, "mihomo-v3", "# v3\nexit 0"))
	if err != nil {
		t.Fatalf("upgrade with a new Mihomo failed: %v\n%s", err, output)
	}
	if !hasCall(calls, "restart hx-pxy-dataplane.service") {
		t.Fatalf("a changed Mihomo must restart the data plane: %v", calls)
	}
	if hasCall(calls, "restart hx-pxy-terminal.service") {
		t.Fatalf("an unchanged hx-pxyd and terminal unit must not restart the terminal helper: %v", calls)
	}
}

var (
	daemonOnce   sync.Once
	daemonBinary string
	daemonErr    error
	daemonOutput []byte
)

// buildDaemon compiles the real hx-pxyd once per test binary, whose `migrate`
// the installer runs (one build: four parallel `go build`s starved the
// timing-sensitive Mihomo tests running beside this package in CI).
func buildDaemon(t *testing.T) string {
	t.Helper()
	daemonOnce.Do(func() {
		dir, err := os.MkdirTemp("", "hx-pxyd-upgrade-test-")
		if err != nil {
			daemonErr = err
			return
		}
		daemonBinary = filepath.Join(dir, "hx-pxyd")
		build := exec.Command("go", "build", "-o", daemonBinary, "./cmd/hx-pxyd")
		build.Env = append(os.Environ(), "CGO_ENABLED=0")
		daemonOutput, daemonErr = build.CombinedOutput()
	})
	if daemonErr != nil {
		t.Fatalf("go build: %v\n%s", daemonErr, daemonOutput)
	}
	return daemonBinary
}

// previousReleaseDatabase writes the database one schema behind this program
// at path (the previous release's), and next to it the database this program
// leaves after migrating it, with the snapshot it takes first.
func previousReleaseDatabase(t *testing.T, path string, keepNewestTable bool) (migrated string) {
	t.Helper()
	ctx := context.Background()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	database, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	_ = database.Close()
	latest := store.LatestSchemaVersion()
	statements := []string{
		fmt.Sprintf("DELETE FROM schema_migrations WHERE version = %d", latest),
		fmt.Sprintf("PRAGMA user_version = %d", latest-1),
		"INSERT INTO system_metadata(key, value, updated_at) VALUES ('kept', 'previous-release', 'now')",
		"PRAGMA wal_checkpoint(TRUNCATE)",
	}
	if !keepNewestTable {
		statements = append([]string{"DROP TABLE port_forwards"}, statements...)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range statements {
		if _, err := raw.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	_ = raw.Close()
	migrated = filepath.Join(t.TempDir(), "migrated.db")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(migrated, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if !keepNewestTable {
		database, err = store.Open(ctx, migrated)
		if err != nil {
			t.Fatal(err)
		}
		_ = database.SetMetadata(ctx, "kept", "written-by-new-version")
		_, _ = database.Status(ctx)
		_ = database.Close()
	}
	return migrated
}

func readKept(t *testing.T, path string) string {
	t.Helper()
	raw, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	var value string
	if err := raw.QueryRow("SELECT value FROM system_metadata WHERE key = 'kept'").Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

// migrateOnStart is the systemctl hook standing in for the new control plane:
// the first time it starts on version, it leaves the migrated database (and
// the snapshot it took first) where the real daemon would.
func (h *upgradeHarness) migrateOnStart(t *testing.T, version, migrated string) string {
	t.Helper()
	database := filepath.Join(h.root, "data", "hx-pxy.db")
	snapshot := store.MigrationBackupPath(database, store.LatestSchemaVersion())
	return h.writeBinary(t, "on-start", fmt.Sprintf(`[ "$1 $2" = "restart hx-pxy.service" ] || exit 0
case "$(readlink -f "${HX_INSTALL_ROOT}/current")" in */%s) ;; *) exit 0 ;; esac
[ -e %q ] && exit 0
cp %q %q && cp %q %q && rm -f %q-wal %q-shm && touch %q`,
		version, h.root+"/migrated-once",
		database, snapshot, migrated, database, database, database, h.root+"/migrated-once"))
}

// TestFailedUpgradeRestoresSymlinkAndDatabase: the new version migrates the
// database and then fails readiness. The installer switches back, and because
// the previous release (no `migrate`) cannot use the new schema, restores the
// pre-migration snapshot: the old version gets its own writable schema back.
func TestFailedUpgradeRestoresSymlinkAndDatabase(t *testing.T) {
	t.Parallel()
	h := newUpgradeHarness(t)
	mihomo := h.writeBinary(t, "mihomo", "exit 0")
	oldBackend := h.writeBinary(t, "hxpxyd-v1", "# previous release without migrate\nexit 0")
	newBackend := buildDaemon(t)
	if output, calls, err := h.upgrade(t, "v1", oldBackend, mihomo); err != nil {
		t.Fatalf("install v1: %v\n%s\n%v", err, output, calls)
	}
	database := filepath.Join(h.root, "data", "hx-pxy.db")
	migrated := previousReleaseDatabase(t, database, false)
	hook := h.migrateOnStart(t, "v2", migrated)

	output, calls, err := h.upgrade(t, "v2", newBackend, mihomo, "HX_TEST_FAIL_VERSION=v2", "HX_TEST_ON_START="+hook)
	if err == nil {
		t.Fatalf("a failing upgrade reported success:\n%s", output)
	}
	if _, statErr := os.Stat(h.root + "/migrated-once"); statErr != nil {
		t.Fatalf("the new version never started:\n%s", output)
	}
	if target, _ := os.Readlink(filepath.Join(h.root, "lib", "current")); filepath.Base(target) != "v1" {
		t.Fatalf("current = %s, want v1\n%s", target, output)
	}
	state, err := store.InspectSchema(context.Background(), database)
	if err != nil || state.Version != store.LatestSchemaVersion()-1 {
		t.Fatalf("database schema after rollback = %+v, %v\n%s", state, err, output)
	}
	if kept := readKept(t, database); kept != "previous-release" {
		t.Fatalf("restored database holds %q", kept)
	}
	if failed, _ := filepath.Glob(database + ".failed-*"); len(failed) != 1 || readKept(t, failed[0]) != "written-by-new-version" {
		t.Fatalf("the migrated database was not kept aside: %v", failed)
	}
	if !hasCall(calls, "stop hx-pxy.service") {
		t.Fatalf("the database was replaced without stopping the control plane: %v", calls)
	}
	record, _ := os.ReadFile(filepath.Join(h.root, "data", "state", "last-upgrade.json"))
	for _, want := range []string{`"from":"v1"`, `"to":"v2"`, `"result":"rolled_back"`, `"database_restored":true`} {
		if !strings.Contains(string(record), want) {
			t.Errorf("last-upgrade.json %s lacks %s", record, want)
		}
	}
}

// TestRollbackKeepsDatabaseInsideCompatWindow: an old version that knows the
// migrated schema's compat_from keeps the migrated database (and its writes).
func TestRollbackKeepsDatabaseInsideCompatWindow(t *testing.T) {
	t.Parallel()
	h := newUpgradeHarness(t)
	mihomo := h.writeBinary(t, "mihomo", "exit 0")
	latest := store.LatestSchemaVersion()
	oldBackend := h.writeBinary(t, "hxpxyd-v1", fmt.Sprintf(`# hx-pxyd-migrate-v1
[ "$1 $2" = "migrate --status" ] && echo '{"exists":true,"version":%d,"supported":%d,"compat_from":%d}'
exit 0`, latest, latest, latest))
	newBackend := buildDaemon(t)
	if output, _, err := h.upgrade(t, "v1", oldBackend, mihomo); err != nil {
		t.Fatalf("install v1: %v\n%s", err, output)
	}
	database := filepath.Join(h.root, "data", "hx-pxy.db")
	hook := h.migrateOnStart(t, "v2", previousReleaseDatabase(t, database, false))
	output, calls, err := h.upgrade(t, "v2", newBackend, mihomo, "HX_TEST_FAIL_VERSION=v2", "HX_TEST_ON_START="+hook)
	if err == nil {
		t.Fatalf("a failing upgrade reported success:\n%s", output)
	}
	if kept := readKept(t, database); kept != "written-by-new-version" || hasCall(calls, "stop hx-pxy.service") {
		t.Fatalf("database inside the window was restored (kept=%q):\n%s", kept, output)
	}
}

// TestMigrationPrecheckFailureSwitchesNothing: a migration that fails on the
// copy aborts before the new version is installed or anything restarts.
func TestMigrationPrecheckFailureSwitchesNothing(t *testing.T) {
	t.Parallel()
	h := newUpgradeHarness(t)
	mihomo := h.writeBinary(t, "mihomo", "exit 0")
	if output, _, err := h.upgrade(t, "v1", h.writeBinary(t, "hxpxyd-v1", "exit 0"), mihomo); err != nil {
		t.Fatalf("install v1: %v\n%s", err, output)
	}
	database := filepath.Join(h.root, "data", "hx-pxy.db")
	previousReleaseDatabase(t, database, true) // the newest table is already there: migrating fails
	before, _ := os.ReadFile(database)
	output, calls, err := h.upgrade(t, "v2", buildDaemon(t), mihomo)
	if err == nil || !strings.Contains(output, "migration pre-check failed") {
		t.Fatalf("precheck failure = %v\n%s", err, output)
	}
	if target, _ := os.Readlink(filepath.Join(h.root, "lib", "current")); filepath.Base(target) != "v1" {
		t.Fatalf("current moved to %s", target)
	}
	if _, statErr := os.Stat(filepath.Join(h.root, "lib", "versions", "v2")); statErr == nil {
		t.Fatal("the rejected version was installed")
	}
	if after, _ := os.ReadFile(database); string(after) != string(before) {
		t.Fatal("the pre-check changed the database")
	}
	for _, call := range calls {
		if strings.HasPrefix(call, "restart ") || strings.HasPrefix(call, "stop ") {
			t.Fatalf("a rejected upgrade touched services: %v", calls)
		}
	}
}

// TestObservationWindowRollsBackLateFailure: ready at first, then failing
// during the observation window, is a failed upgrade.
func TestObservationWindowRollsBackLateFailure(t *testing.T) {
	t.Parallel()
	h := newUpgradeHarness(t)
	mihomo := h.writeBinary(t, "mihomo", "exit 0")
	if output, _, err := h.upgrade(t, "v1", h.writeBinary(t, "hxpxyd-v1", "# v1\nexit 0"), mihomo); err != nil {
		t.Fatalf("install v1: %v\n%s", err, output)
	}
	// curl answers ready once for v2, then fails.
	curl := filepath.Join(h.stubs, "curl")
	if err := os.WriteFile(curl, []byte(`#!/usr/bin/env bash
case "$(readlink -f "${HX_INSTALL_ROOT}/current")" in
  */v2) [ -e "${HX_TEST_LOG}.ready" ] && exit 22; touch "${HX_TEST_LOG}.ready" ;;
esac
exit 0
`), 0o755); err != nil {
		t.Fatal(err)
	}
	output, _, err := h.upgrade(t, "v2", h.writeBinary(t, "hxpxyd-v2", "# v2\nexit 0"), mihomo, "HX_UPGRADE_OBSERVE_SECONDS=5")
	if err == nil || !strings.Contains(output, "stopped passing health checks") {
		t.Fatalf("late failure = %v\n%s", err, output)
	}
	if target, _ := os.Readlink(filepath.Join(h.root, "lib", "current")); filepath.Base(target) != "v1" {
		t.Fatalf("current = %s, want v1", target)
	}
}
