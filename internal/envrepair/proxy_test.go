package envrepair

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/sysproxy"
)

const currentMixed = 17897

// The owner's machine: kioslaverc at the current port, GSettings left at
// 12334 by an older hx-pxy, nothing listening there.
func newStaleGSettings(t *testing.T, proxyOn bool) *fakeSystem {
	f := newFake(t)
	f.base.Daemon.Ports = []int{currentMixed}
	f.base.Daemon.PastPorts = HistoricalPorts()
	f.base.Daemon.SystemProxyOn, f.base.Daemon.MixedPort = proxyOn, currentMixed
	f.base.Listening = map[int]Listener{currentMixed: {PID: 50, UID: selfUID}}
	f.stores["kde"] = manualAt(currentMixed)
	f.stores["gsettings"] = manualAt(12334)
	return f
}

func TestStaleGSettingsPointsAtCurrentPortAndUndoes(t *testing.T) {
	ctx := context.Background()
	f := newStaleGSettings(t, true)
	repairer, _ := NewRepairer(f, f.backupDir)
	preview, err := repairer.Plan(ctx)
	if err != nil || len(preview.Actions) != 1 {
		t.Fatalf("preview %v %v", kinds(preview.Actions), err)
	}
	action := preview.Actions[0]
	if action.ID != "system_proxy:gsettings:12334" || !action.Executable() || !action.Undoable || action.step.ProxyTo.Port != currentMixed {
		t.Fatalf("action %+v", action)
	}
	before := maps.Clone(f.stores["gsettings"])
	result, err := repairer.Apply(ctx, []string{action.ID})
	if err != nil || result.Results[0].Status != StatusDone || f.unbacked != 0 {
		t.Fatalf("apply %+v %v unbacked %d", result, err, f.unbacked)
	}
	if got := f.stores["gsettings"]; got["mode"] != "manual" || got["port"] != "17897" {
		t.Fatalf("gsettings after = %+v", got)
	}
	if again, _ := repairer.Plan(ctx); len(again.Actions) != 0 {
		t.Fatalf("repaired store still listed: %v", kinds(again.Actions))
	}
	if _, err := repairer.Undo(ctx, result.BackupID); err != nil || !maps.Equal(f.stores["gsettings"], before) {
		t.Fatalf("undo %v: %v", err, f.stores["gsettings"])
	}
}

func TestStaleGSettingsTurnedOffWhileProxyIsOff(t *testing.T) {
	f := newStaleGSettings(t, false)
	actions := plan(t, f)
	if len(actions) != 1 || actions[0].step.ProxyTo != nil {
		t.Fatalf("actions %+v", actions)
	}
	repairer, _ := NewRepairer(f, f.backupDir)
	if _, err := repairer.Apply(context.Background(), kinds(actions)); err != nil {
		t.Fatal(err)
	}
	if got := f.stores["gsettings"]; got["mode"] != "none" {
		t.Fatalf("gsettings after = %+v", got)
	}
}

func TestStaleProxyOwnership(t *testing.T) {
	cases := []struct {
		name       string
		port       int
		foreign    []int
		executable bool
	}{
		{"historical default", 7897, nil, true},
		{"service role block", 17899, nil, true},
		{"verge settings win over history", 7897, []int{7897}, false},
		{"unknown port", 2334, nil, false},
	}
	for _, c := range cases {
		f := newStaleGSettings(t, true)
		f.base.Daemon.ForeignPorts = c.foreign
		f.stores["gsettings"] = manualAt(c.port)
		actions := plan(t, f)
		if len(actions) != 1 || actions[0].Executable() != c.executable {
			t.Errorf("%s: %+v", c.name, actions)
		}
	}
}

func TestOwnPortWaitingForMihomoIsNotResidue(t *testing.T) {
	f := newStaleGSettings(t, true)
	f.base.Listening = map[int]Listener{}
	f.stores["gsettings"] = manualAt(17897)
	if got := plan(t, f); len(got) != 0 {
		t.Fatalf("the current port while Mihomo is down is not residue: %v", kinds(got))
	}
}

func TestOwnEnvironmentFileNamesOurPorts(t *testing.T) {
	f := newStaleGSettings(t, true)
	f.base.Daemon.PastPorts = nil
	f.stores["gsettings"] = manualAt(12999)
	path := envDir + "/90-hx-pxy.conf"
	f.files[path] = []byte(sysproxy.OwnEnvironmentMarker + "\nhttp_proxy=http://127.0.0.1:12999\nno_proxy=localhost\n")
	actions := plan(t, f)
	want := []string{"system_proxy:gsettings:12999", "environment_file:" + path}
	if got := kinds(actions); !slices.Equal(got, want) {
		t.Fatalf("actions %v", got)
	}
	for _, action := range actions {
		if !action.Executable() {
			t.Fatalf("not executable: %+v", action)
		}
	}
	if after := string(actions[1].step.After); after != sysproxy.OwnEnvironmentMarker+"\nhttp_proxy=http://127.0.0.1:17897\nno_proxy=localhost\n" {
		t.Fatalf("environment file after = %q", after)
	}
}

func TestProxyStatesListEveryBackend(t *testing.T) {
	f := newStaleGSettings(t, true)
	f.files[envDir+"/50-mine.conf"] = []byte("EDITOR=vim\nhttps_proxy=http://127.0.0.1:7897\n")
	f.stores["env"] = manualAt(12334) // the same file as environment.d lists it
	facts, _ := f.Facts(context.Background())
	states := ProxyStates(facts)
	want := []ProxyState{
		{Backend: "gsettings", Label: BackendLabel("gsettings"), Mode: "manual", Host: "127.0.0.1", Port: 12334, Owner: OwnerHXPxy},
		{Backend: "kde", Label: BackendLabel("kde"), Mode: "manual", Host: "127.0.0.1", Port: currentMixed, Listening: true, Owner: OwnerHXPxy},
		{Backend: "environment.d/50-mine.conf", Label: "environment.d/50-mine.conf", Mode: "manual", Host: "127.0.0.1", Port: 7897, Owner: OwnerHXPxy},
	}
	if !slices.Equal(states, want) {
		t.Fatalf("states = %+v", states)
	}
}

// A backup the 0.3.19 envfix wrote (op desktop_proxy) still undoes.
func TestUndoOfAnOldDesktopBackup(t *testing.T) {
	f := newFake(t)
	f.stores["gsettings"] = map[string]string{"mode": "none"}
	old := Backup{ID: "20261229T150000Z-abcd0123", Entries: []Entry{{
		Action: Action{ID: "system_proxy:kde:7897"},
		Step:   Step{Op: OpDesktop, DesktopBefore: &DesktopProxy{Desktop: "gnome", Values: manualAt(7897)}},
	}}}
	encoded, _ := json.Marshal(old)
	if err := os.WriteFile(filepath.Join(f.backupDir, old.ID+".json"), encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	repairer, _ := NewRepairer(f, f.backupDir)
	if _, err := repairer.Undo(context.Background(), old.ID); err != nil || f.stores["gsettings"]["mode"] != "manual" {
		t.Fatalf("undo %v: %v", err, f.stores["gsettings"])
	}
}
