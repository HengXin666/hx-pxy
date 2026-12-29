package clientprofile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fakeSystemctl answers is-enabled / is-active like systemctl: a disabled or
// inactive unit prints its state and exits non-zero.
type fakeSystemctl struct {
	enabled, active string
	err             error
	calls           int
}

func (f *fakeSystemctl) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls++
	if name != "systemctl" || len(args) != 2 || args[1] != VergeServiceUnit {
		return nil, errors.New("unexpected command")
	}
	if f.err != nil {
		return nil, f.err
	}
	state := f.active
	if args[0] == "is-enabled" {
		state = f.enabled
	}
	var exitErr error
	if state != "enabled" && state != "active" {
		exitErr = errors.New("exit status 1")
	}
	if state == "" {
		return nil, exitErr
	}
	return []byte(state + "\n"), exitErr
}

func fakeProc(t *testing.T, comms map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for pid, comm := range comms {
		directory := filepath.Join(root, pid)
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatal(err)
		}
		if comm == "" {
			continue // a process without a readable comm
		}
		if err := os.WriteFile(filepath.Join(directory, "comm"), []byte(comm+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestVergeDetectorServiceStates(t *testing.T) {
	cases := []struct {
		name    string
		fake    fakeSystemctl
		service *ForeignService
	}{
		{"enabled and active", fakeSystemctl{enabled: "enabled", active: "active"},
			&ForeignService{Name: VergeServiceUnit, Enabled: true, Active: true, UnitFileState: "enabled", ActiveState: "active"}},
		{"disabled and inactive", fakeSystemctl{enabled: "disabled", active: "inactive"},
			&ForeignService{Name: VergeServiceUnit, UnitFileState: "disabled", ActiveState: "inactive"}},
		{"not installed", fakeSystemctl{enabled: "not-found", active: "inactive"}, nil},
		{"no output", fakeSystemctl{}, nil},
		{"systemctl missing", fakeSystemctl{err: &exec.Error{Name: "systemctl", Err: exec.ErrNotFound}}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := tc.fake
			detector := &VergeDetector{Run: fake.run, ProcRoot: fakeProc(t, nil)}
			got := detector.Detect(context.Background())
			if !reflect.DeepEqual(got.Service, tc.service) {
				t.Fatalf("service = %+v, want %+v", got.Service, tc.service)
			}
			if got.Found() != (tc.service != nil) {
				t.Fatalf("found = %v", got.Found())
			}
		})
	}
}

func TestVergeDetectorProcesses(t *testing.T) {
	root := fakeProc(t, map[string]string{
		"812":  "verge-mihomo",
		"77":   "clash-verge-ser", // clash-verge-service cut to 15
		"1300": "verge-mihomo-al", // verge-mihomo-alpha cut to 15
		"90":   "clash-verge",
		"91":   "mihomo",
		"92":   "",
		"self": "verge-mihomo",
	})
	detector := &VergeDetector{ProcRoot: root}
	got := detector.Detect(context.Background())
	want := []ForeignProcess{{77, "clash-verge-ser"}, {90, "clash-verge"}, {812, "verge-mihomo"}, {1300, "verge-mihomo-al"}}
	if !reflect.DeepEqual(got.Processes, want) || got.Service != nil {
		t.Fatalf("got %+v, want processes %+v", got, want)
	}
	if missing := (&VergeDetector{ProcRoot: filepath.Join(root, "absent")}).Detect(context.Background()); missing.Found() || missing.Processes == nil {
		t.Fatalf("no /proc: %+v", missing)
	}
}

func TestVergeDetectorCaches(t *testing.T) {
	fake := &fakeSystemctl{enabled: "enabled", active: "active"}
	now := time.Unix(1000, 0)
	detector := &VergeDetector{Run: fake.run, ProcRoot: fakeProc(t, nil), TTL: 10 * time.Second, Now: func() time.Time { return now }}
	detector.Detect(context.Background())
	detector.Detect(context.Background())
	if fake.calls != 2 {
		t.Fatalf("systemctl calls = %d, want 2 (one detection)", fake.calls)
	}
	now = now.Add(11 * time.Second)
	detector.Detect(context.Background())
	if fake.calls != 4 {
		t.Fatalf("systemctl calls = %d after the TTL, want 4", fake.calls)
	}
}

func TestForeignProxyTUN(t *testing.T) {
	foreign := []string{"Meta", "tun0", "wg0"}
	if got := (ForeignProxy{}).withTUN(foreign).TUN; !reflect.DeepEqual(got, []string{"Meta"}) {
		t.Fatalf("no Verge: tun = %v, want only Meta", got)
	}
	verge := ForeignProxy{Processes: []ForeignProcess{{1, "verge-mihomo"}}}
	if got := verge.withTUN(foreign).TUN; !reflect.DeepEqual(got, foreign) {
		t.Fatalf("Verge running: tun = %v, want every foreign TUN", got)
	}
}

func TestStatusForeignProxyEmptyArrays(t *testing.T) {
	detector := &VergeDetector{Run: (&fakeSystemctl{enabled: "not-found"}).run, ProcRoot: fakeProc(t, map[string]string{"1": "systemd"})}
	service, _, _ := newTestService(t, WithVergeDetector(detector))
	status, err := service.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"foreignProxy":{"processes":[],"tun":[]}`) {
		t.Fatalf("status JSON = %s", encoded)
	}
}

func TestStatusAndStartupReportVerge(t *testing.T) {
	detector := &VergeDetector{
		Run:      (&fakeSystemctl{enabled: "enabled", active: "active"}).run,
		ProcRoot: fakeProc(t, map[string]string{"4242": "verge-mihomo"}),
	}
	var logs bytes.Buffer
	service, dataplane, _ := newTestService(t, WithVergeDetector(detector), WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	dataplane.tun = TUNAvailability{Reason: TUNReasonForeignTUN, Foreign: []string{"Mihomo"}}
	status, err := service.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := status.ForeignProxy
	if got.Service == nil || !got.Service.Enabled || !got.Service.Active || len(got.Processes) != 1 || got.Processes[0].PID != 4242 || !reflect.DeepEqual(got.TUN, []string{"Mihomo"}) {
		t.Fatalf("foreignProxy = %+v", got)
	}
	if err := service.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Verge here and no role yet: the service role, which only notes it.
	line := logs.String()
	if strings.Count(line, "the service role leaves it alone") != 1 || strings.Contains(line, "level=WARN") ||
		!strings.Contains(line, "pids=4242:verge-mihomo") || !strings.Contains(line, "service="+VergeServiceUnit) {
		t.Fatalf("startup log = %s", line)
	}
}
