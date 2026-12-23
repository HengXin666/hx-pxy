package hxpxy

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// upgradeHarness runs install.sh's install_or_upgrade unprivileged: every path
// is under a temp root (HX_INSTALL_ROOT, HX_DATA_DIR, HX_UNIT_DIR, ...), and
// systemctl / curl / chown / install are stubs on PATH. The systemctl stub
// appends each call to calls.log; curl's /health/ready fails while current
// points at the version named by HX_TEST_FAIL_VERSION.
type upgradeHarness struct {
	root, stubs, log, web string
	env                  []string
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
