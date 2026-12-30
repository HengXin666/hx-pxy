package envrepair

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/sysproxy"
)

// fakeSystem is a machine in memory; nothing here touches the real one.
type fakeSystem struct {
	t         *testing.T
	backupDir string
	base      Facts
	files     map[string][]byte
	stores    map[string]map[string]string
	rules     []Rule
	killed    []int
	denyRules bool
	// changes counts changes made while no backup listed them yet.
	unbacked int
}

const (
	envDir   = "/home/u/.config/environment.d"
	selfUID  = 1000
	ourDir   = "/home/u/.local/share/hx-pxy/runtime"
	verge    = "/home/u/.local/share/io.github.clash-verge-rev.clash-verge-rev"
	ourPort  = 7890
	deadPort = 7897
)

func newFake(t *testing.T) *fakeSystem {
	return &fakeSystem{
		t: t, backupDir: t.TempDir(), files: map[string][]byte{}, stores: map[string]map[string]string{},
		base: Facts{
			Daemon:      Daemon{Ports: []int{ourPort}, Mihomo: []int{50, 51}, MihomoKnown: true, RuntimeDir: ourDir, SelfUID: selfUID},
			TableRoutes: map[uint32]int{254: 3},
			Listening:   map[int]Listener{ourPort: {PID: 50, UID: selfUID}},
		},
	}
}

func (f *fakeSystem) Facts(context.Context) (Facts, error) {
	facts := f.base
	for _, name := range slices.Sorted(maps.Keys(f.stores)) {
		keys := f.stores[name]
		port, _ := strconv.Atoi(keys["port"])
		facts.ProxyBackends = append(facts.ProxyBackends, sysproxy.BackendValue{Name: name, Mode: keys["mode"], Host: keys["host"], Port: port})
	}
	for _, path := range slices.Sorted(maps.Keys(f.files)) {
		file := File{Path: path, Content: f.files[path]}
		if filepath.Dir(path) == envDir {
			facts.EnvironmentFiles = append(facts.EnvironmentFiles, file)
		}
	}
	facts.Rules = slices.Clone(f.rules)
	return facts, nil
}

// backedUp checks that the change about to be made is already in a backup
// on disk.
func (f *fakeSystem) backedUp() {
	entries, _ := os.ReadDir(f.backupDir)
	if len(entries) == 0 {
		f.unbacked++
	}
}

func (f *fakeSystem) ReadFile(path string) ([]byte, bool, error) {
	content, ok := f.files[path]
	return slices.Clone(content), ok, nil
}

func (f *fakeSystem) WriteFile(path string, content []byte) error {
	f.backedUp()
	if content == nil {
		delete(f.files, path)
		return nil
	}
	f.files[path] = slices.Clone(content)
	return nil
}

func (f *fakeSystem) ReadProxy(_ context.Context, backend string) (map[string]string, error) {
	return maps.Clone(f.stores[backend]), nil
}

func (f *fakeSystem) RestoreProxy(_ context.Context, backend string, keys map[string]string) error {
	f.stores[backend] = maps.Clone(keys)
	return nil
}

// PointProxy keeps a backend's keys as mode, host and port; the keys are
// opaque to envrepair, which only hands them back.
func (f *fakeSystem) PointProxy(_ context.Context, backend string, to *ProxyTarget) error {
	f.backedUp()
	keys := maps.Clone(f.stores[backend])
	if to == nil {
		keys["mode"] = "none"
	} else {
		keys = manualAt(to.Port)
	}
	f.stores[backend] = keys
	return nil
}

func manualAt(port int) map[string]string {
	return map[string]string{"mode": "manual", "host": "127.0.0.1", "port": strconv.Itoa(port)}
}

func (f *fakeSystem) DeleteRule(_ context.Context, raw []byte) error {
	f.backedUp()
	if f.denyRules {
		return ErrPrivilege
	}
	f.rules = slices.DeleteFunc(f.rules, func(rule Rule) bool { return bytes.Equal(rule.Raw, raw) })
	return nil
}

func (f *fakeSystem) AddRule(_ context.Context, raw []byte) error {
	f.rules = append(f.rules, Rule{Family: raw[0], Raw: slices.Clone(raw), Priority: uint32(raw[1])<<8 | uint32(raw[2])})
	return nil
}

func (f *fakeSystem) Terminate(pid int, _ uint64) error {
	f.backedUp()
	f.killed = append(f.killed, pid)
	return nil
}

func rule(priority uint32, table uint32, protocol uint8) Rule {
	raw := []byte{2, byte(priority >> 8), byte(priority), byte(table), protocol, 0, 0, 0, 0, 0, 0, 0}
	return Rule{Family: 2, Priority: priority, Table: table, Protocol: protocol, Raw: raw}
}

func kinds(actions []Action) []string {
	var out []string
	for _, action := range actions {
		out = append(out, action.ID)
	}
	return out
}

func plan(t *testing.T, f *fakeSystem) []Action {
	t.Helper()
	facts, _ := f.Facts(context.Background())
	return PlanFacts(facts)
}

func TestPlanDesktopProxyOnlyAtDeadPort(t *testing.T) {
	f := newFake(t)
	f.stores["kde"] = manualAt(7897)
	actions := plan(t, f)
	if len(actions) != 1 || actions[0].Privilege != PrivilegeReport || actions[0].Executable() {
		t.Fatalf("a dead port that is not hx-pxy's (Verge's 7897) is only reported: %+v", actions)
	}
	f.base.Daemon.Ports = append(f.base.Daemon.Ports, deadPort)
	actions = plan(t, f)
	if len(actions) != 1 || actions[0].ID != "system_proxy:kde:7897" || actions[0].Privilege != PrivilegeUser {
		t.Fatalf("our dead port is repaired: %+v", actions)
	}
	f.base.Listening[deadPort] = Listener{PID: 77, UID: selfUID}
	if got := plan(t, f); len(got) != 0 {
		t.Fatalf("live port is not residue: %v", kinds(got))
	}
}

func TestPlanEnvironmentFile(t *testing.T) {
	f := newFake(t)
	const oursDead = 7895
	f.base.Daemon.Ports = append(f.base.Daemon.Ports, oursDead)
	f.files[envDir+"/90-hx-pxy.conf"] = []byte("# hx\nhttp_proxy=http://127.0.0.1:7895\nno_proxy=localhost\n")
	f.files[envDir+"/50-mine.conf"] = []byte("EDITOR=vim\nHTTPS_PROXY=http://localhost:7895\nall_proxy=socks5://10.0.0.1:1080\nhttp_proxy=http://127.0.0.1:7897\n")
	f.files[envDir+"/60-live.conf"] = []byte("http_proxy=http://127.0.0.1:7890\n")
	actions := plan(t, f)
	want := []string{"environment_file:" + envDir + "/50-mine.conf", "environment_file_foreign:" + envDir + "/50-mine.conf",
		"environment_file:" + envDir + "/90-hx-pxy.conf"}
	if got := kinds(actions); !slices.Equal(got, want) {
		t.Fatalf("actions: %v", got)
	}
	if want := "EDITOR=vim\nall_proxy=socks5://10.0.0.1:1080\nhttp_proxy=http://127.0.0.1:7897\n"; string(actions[0].step.After) != want {
		t.Fatalf("only our lines go, kept %q", actions[0].step.After)
	}
	if actions[1].Privilege != PrivilegeReport {
		t.Fatalf("another program's dead port is only reported: %+v", actions[1])
	}
	if actions[2].step.After != nil {
		t.Fatalf("a file with only proxy lines is removed, got %q", actions[2].step.After)
	}
}

func TestPlanIPRulesNeedEmptyTableAndGoneOwner(t *testing.T) {
	f := newFake(t)
	f.rules = []Rule{rule(9100, 2468, 0), rule(9101, 254, 0), rule(8990, 254, 0xa1), rule(8990, 254, 0), rule(9000, 2022, 0), rule(32766, 254, 0)}
	got := plan(t, f)
	if len(got) != 4 {
		t.Fatalf("want hx-pxy (2), bypass (1) and Clash (1), got %v", kinds(got))
	}
	for _, action := range got {
		clash := strings.Contains(action.ID, ":9000:")
		if clash && (action.Privilege != PrivilegeReport || action.Executable()) {
			t.Fatalf("Clash rules are never changed: %+v", action)
		}
		if !clash && (action.Privilege != PrivilegeNetAdmin || !action.Undoable || !strings.HasPrefix(action.Manual, "sudo ip rule del priority ")) {
			t.Fatalf("rule action %+v", action)
		}
	}
	f.base.TableRoutes[2468] = 4
	f.base.TableRoutes[2022] = 1
	if got := kinds(plan(t, f)); len(got) != 1 {
		t.Fatalf("tables with routes keep their rules; only the bypass ones are left: %v", got)
	}
	f.base.TableRoutes = map[uint32]int{}
	f.base.TUNLinks = []string{"Meta"}
	got = plan(t, f)
	for _, action := range got {
		if strings.Contains(action.ID, ":9000:") {
			t.Fatal("Clash rules stay while any TUN exists")
		}
	}
	f.base.TUNLinks = []string{OwnTUNDevice}
	if got := plan(t, f); len(got) != 0 {
		t.Fatalf("our TUN is up: nothing is residue, got %v", kinds(got))
	}
}

func TestPlanStaleMihomoIsOnlyOurs(t *testing.T) {
	f := newFake(t)
	f.base.Processes = []Process{
		{PID: 50, UID: selfUID, Comm: "mihomo", Args: []string{"mihomo", "-d", ourDir, "-f", "a.yaml"}},
		{PID: 51, UID: selfUID, Comm: "mihomo", Args: []string{"mihomo", "-d", ourDir, "-f", "a.yaml"}}, // draining
		{PID: 60, UID: selfUID, Comm: "mihomo", StartTime: 9, Args: []string{"mihomo", "-d", ourDir + "/", "-f", "a.yaml"}},
		{PID: 61, UID: selfUID, Comm: "mihomo", Args: []string{"mihomo", "-t", "-d", ourDir}},
		{PID: 62, UID: selfUID, Comm: "verge-mihomo", Args: []string{"verge-mihomo", "-d", verge}},
		{PID: 63, UID: 0, Comm: "mihomo", Args: []string{"mihomo", "-d", ourDir}},
	}
	actions := plan(t, f)
	if got := kinds(actions); !slices.Equal(got, []string{"stale_mihomo:60:9"}) {
		t.Fatalf("stale: %v", got)
	}
	if actions[0].Undoable {
		t.Fatal("a terminated process cannot be undone")
	}
	f.base.Daemon.MihomoKnown = false
	if got := plan(t, f); len(got) != 0 {
		t.Fatalf("without knowing our pid nothing is ended: %v", kinds(got))
	}
}

func TestPlanForeignPortIsReportOnly(t *testing.T) {
	f := newFake(t)
	f.base.Daemon.Ports = []int{ourPort, 7891, 7892}
	f.base.Listening[7891] = Listener{PID: 0, UID: 0}
	f.base.Listening[7892] = Listener{PID: 0, UID: selfUID} // our non-dumpable Mihomo
	actions := plan(t, f)
	if len(actions) != 1 || actions[0].ID != "foreign_port:7891" || actions[0].Privilege != PrivilegeReport {
		t.Fatalf("actions %v", kinds(actions))
	}
}

func TestPlanResolvConfIsManual(t *testing.T) {
	f := newFake(t)
	f.base.ResolvConf = []byte("# x\nnameserver 198.18.0.2\nnameserver 1.1.1.1\n")
	actions := plan(t, f)
	if len(actions) != 1 || actions[0].Privilege != PrivilegeRoot || actions[0].Manual == "" || actions[0].Executable() {
		t.Fatalf("actions %+v", actions)
	}
	f.base.TUNLinks = []string{"Meta"}
	if got := plan(t, f); len(got) != 0 {
		t.Fatalf("a TUN may answer the fake-ip DNS: %v", kinds(got))
	}
}

func TestApplyBacksUpThenUndoRestores(t *testing.T) {
	ctx := context.Background()
	f := newFake(t)
	f.base.Daemon.Ports = append(f.base.Daemon.Ports, deadPort)
	kde := manualAt(7897)
	f.stores["kde"] = maps.Clone(kde)
	envPath := envDir + "/90-hx-pxy.conf"
	envContent := []byte("http_proxy=http://127.0.0.1:7897\n")
	f.files[envPath] = slices.Clone(envContent)
	f.rules = []Rule{rule(9100, 2468, 0)}
	f.base.Processes = []Process{{PID: 60, UID: selfUID, Comm: "mihomo", Args: []string{"mihomo", "-d", ourDir}}}
	f.base.ResolvConf = []byte("nameserver 198.18.0.2\n")
	repairer, err := NewRepairer(f, f.backupDir)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := repairer.Plan(ctx)
	if err != nil || len(preview.Actions) != 5 {
		t.Fatalf("preview %v %v", kinds(preview.Actions), err)
	}
	result, err := repairer.Apply(ctx, kinds(preview.Actions))
	if err != nil {
		t.Fatal(err)
	}
	done := 0
	for _, r := range result.Results {
		if r.Status == StatusDone {
			done++
		} else if r.Status != StatusManual {
			t.Fatalf("result %+v", r)
		}
	}
	if done != 4 || result.BackupID == "" || f.unbacked != 0 {
		t.Fatalf("result %+v unbacked %d", result, f.unbacked)
	}
	if f.stores["kde"]["mode"] != "none" || f.files[envPath] != nil || len(f.rules) != 0 || !slices.Equal(f.killed, []int{60}) {
		t.Fatalf("not repaired: %+v %q %v %v", f.stores, f.files[envPath], f.rules, f.killed)
	}
	backups, err := repairer.Backups()
	if err != nil || len(backups) != 1 || len(backups[0].Entries) != 4 {
		t.Fatalf("backups %+v %v", backups, err)
	}
	undone, err := repairer.Undo(ctx, result.BackupID)
	if err != nil || undone.UndoneAt == nil {
		t.Fatalf("undo %+v %v", undone, err)
	}
	f.stores["kde"]["mode"] = "auto" // changed after the undo
	if again, err := repairer.Undo(ctx, result.BackupID); err != nil || f.stores["kde"]["mode"] != "auto" || again.UndoneAt == nil {
		t.Fatalf("a second undo must not replay: %v %v", err, f.stores["kde"])
	}
	f.stores["kde"]["mode"] = "manual"
	if !maps.Equal(f.stores["kde"], kde) || !bytes.Equal(f.files[envPath], envContent) || len(f.rules) != 1 || !bytes.Equal(f.rules[0].Raw, rule(9100, 2468, 0).Raw) {
		t.Fatalf("not restored: %+v %q %v", f.stores, f.files[envPath], f.rules)
	}
}

func TestApplyGoneManualAndNoPrivilege(t *testing.T) {
	ctx := context.Background()
	f := newFake(t)
	f.rules = []Rule{rule(9100, 2468, 0)}
	f.base.ResolvConf = []byte("nameserver 198.18.0.2\n")
	f.denyRules = true
	repairer, _ := NewRepairer(f, f.backupDir)
	preview, _ := repairer.Plan(ctx)
	ids := append(kinds(preview.Actions), "environment_file:/gone")
	result, err := repairer.Apply(ctx, ids)
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[Status]int{}
	for _, r := range result.Results {
		statuses[r.Status]++
		if r.Status == StatusNoPrivilege && !strings.HasPrefix(r.Manual, "sudo ip rule del") {
			t.Fatalf("no privilege needs the manual command: %+v", r)
		}
	}
	if statuses[StatusNoPrivilege] != 1 || statuses[StatusManual] != 1 || statuses[StatusGone] != 1 {
		t.Fatalf("statuses %v", statuses)
	}
	if result.BackupID != "" {
		t.Fatalf("nothing changed, no backup: %+v", result)
	}
	if backups, _ := repairer.Backups(); len(backups) != 0 {
		t.Fatalf("failed change left a backup: %+v", backups)
	}
}

func TestUndoUnknownBackup(t *testing.T) {
	f := newFake(t)
	repairer, _ := NewRepairer(f, f.backupDir)
	for _, id := range []string{"missing", "../etc", ""} {
		if _, err := repairer.Undo(context.Background(), id); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%q: %v", id, err)
		}
	}
}

// With Clash Verge installed and running beside hx-pxy, nothing of it is
// ever an executable action (owner decision 2026-12-29).
func TestPlanNeverChangesClash(t *testing.T) {
	f := newFake(t)
	f.stores["kde"] = manualAt(7897)
	f.files[envDir+"/80-verge.conf"] = []byte("http_proxy=http://127.0.0.1:7897\n")
	f.rules = []Rule{rule(9000, 2022, 0), rule(9001, 0, 0)}
	f.base.Processes = []Process{{PID: 70, UID: selfUID, Comm: "verge-mihomo", Args: []string{"verge-mihomo", "-d", verge}}}
	f.base.Daemon.Ports = []int{ourPort, 7891}
	f.base.Listening[7891] = Listener{PID: 70, UID: selfUID}
	for _, action := range plan(t, f) {
		if action.Executable() {
			t.Fatalf("Clash's %s would be changed", action.ID)
		}
	}
}
