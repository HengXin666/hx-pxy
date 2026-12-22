package portforward

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const handWrittenUnit = `[Unit]
Description=forward dev VM port 8787
After=network-online.target

[Service]
ExecStart=/usr/bin/ssh -N -o BatchMode=yes -o ExitOnForwardFailure=yes -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -L 127.0.0.1:18787:127.0.0.1:8787 loli@192.0.2.10
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
`

func TestParseUnitReadsHandWrittenForward(t *testing.T) {
	candidate, ok := parseUnit([]byte(handWrittenUnit))
	if !ok {
		t.Fatal("unit not recognized")
	}
	want := Candidate{Target: "loli@192.0.2.10", LocalHost: "127.0.0.1", LocalPort: 18787,
		RemoteHost: "127.0.0.1", RemotePort: 8787, Supported: true}
	if candidate != want {
		t.Fatalf("candidate = %+v, want %+v", candidate, want)
	}
}

func TestParseUnitVariants(t *testing.T) {
	cases := []struct {
		name      string
		exec      string
		ok        bool
		supported bool
		target    string
		local     string
		localPort int
		identity  string
	}{
		{"continuation and combined flags", "-/usr/bin/ssh -NT \\\n  -L15721:localhost:15721 -p 2222 -l loli -i ~/.ssh/dev example.com",
			true, true, "loli@example.com:2222", "127.0.0.1", 15721, "~/.ssh/dev"},
		{"three part -L binds loopback", "ssh -N -L 9000:db.example.com:5432 example.com", true, true, "example.com", "127.0.0.1", 9000, ""},
		{"quoted ipv6 bind", `ssh -N -L "[::1]:9001:127.0.0.1:80" -- user@example.com`, true, true, "user@example.com", "::1", 9001, ""},
		{"remote forward is unsupported", "ssh -N -L 1:127.0.0.1:2 -R 3:127.0.0.1:4 example.com", true, false, "example.com", "127.0.0.1", 1, ""},
		{"jump host is unsupported", "ssh -N -J bastion -L 1:127.0.0.1:2 example.com", true, false, "example.com", "127.0.0.1", 1, ""},
		{"proxy command is unsupported", "ssh -N -o ProxyCommand=nc -L 1:127.0.0.1:2 example.com", true, false, "example.com", "127.0.0.1", 1, ""},
		{"two forwards are unsupported", "ssh -N -L 1:127.0.0.1:2 -L 3:127.0.0.1:4 example.com", true, false, "example.com", "127.0.0.1", 1, ""},
		{"no -N is not a forward unit", "ssh -L 1:127.0.0.1:2 example.com", false, false, "", "", 0, ""},
		{"no -L is not a forward unit", "ssh -N example.com", false, false, "", "", 0, ""},
		{"not ssh", "/usr/bin/autossh -M 0 -N -L 1:127.0.0.1:2 example.com", false, false, "", "", 0, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			candidate, ok := parseUnit([]byte("[Service]\nExecStart=" + tc.exec + "\n"))
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v (%+v)", ok, tc.ok, candidate)
			}
			if !ok {
				return
			}
			if candidate.Supported != tc.supported || candidate.Target != tc.target || candidate.LocalHost != tc.local ||
				candidate.LocalPort != tc.localPort || candidate.Identity != tc.identity {
				t.Fatalf("candidate = %+v", candidate)
			}
			if !candidate.Supported && candidate.Reason == "" {
				t.Fatal("unsupported candidate without a reason")
			}
		})
	}
}

func TestParseUnitIgnoresOtherSections(t *testing.T) {
	if _, ok := parseUnit([]byte("[Unit]\nExecStart=ssh -N -L 1:a:2 b\n")); ok {
		t.Fatal("ExecStart outside [Service] accepted")
	}
}

func TestUnitsScanAndCandidate(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("vm-fwd-18787.service", handWrittenUnit)
	write("other.service", "[Service]\nExecStart=/usr/bin/sleep 1\n")
	write("template@.service", handWrittenUnit)
	write("notes.txt", handWrittenUnit)
	systemctl := newFakeSystemctl()
	systemctl.active["vm-fwd-18787.service"], systemctl.enabled["vm-fwd-18787.service"] = true, true
	units := &Units{Dir: dir, Systemctl: systemctl.run}

	candidates, err := units.Scan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 1 || candidates[0].Unit != "vm-fwd-18787.service" || candidates[0].Name != "vm-fwd-18787" ||
		!candidates[0].Active || !candidates[0].UnitEnabled {
		t.Fatalf("candidates = %+v", candidates)
	}
	if _, err := units.Candidate(context.Background(), "../etc/x.service"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("path escape: err = %v", err)
	}
	if _, err := units.Candidate(context.Background(), "other.service"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("non-forward unit: err = %v", err)
	}
	missing := &Units{Dir: filepath.Join(dir, "missing")}
	if found, err := missing.Scan(context.Background()); err != nil || len(found) != 0 {
		t.Fatalf("missing dir: %v %v", found, err)
	}
}

func TestSplitCommand(t *testing.T) {
	words, err := splitCommand(`ssh -o "Foo Bar" 'a b' c\ d`)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"ssh", "-o", "Foo Bar", "a b", "c d"}
	if len(words) != len(want) {
		t.Fatalf("words = %q", words)
	}
	for index := range want {
		if words[index] != want[index] {
			t.Fatalf("words = %q, want %q", words, want)
		}
	}
	if _, err := splitCommand(`ssh "open`); err == nil {
		t.Fatal("unterminated quote accepted")
	}
}
