package mihomo

import (
	"context"
	"errors"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestCompileAddsClientProbeOnlyWhenEnabled(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	document := clientTestDocument()
	compiler.SetClientSource(staticClientSource{document: document})
	plain, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if hasNamed(decodeDocument(t, plain.YAML)["listeners"], clientprofile.ProbeGroup) {
		t.Fatal("no probe listener before a test allocated the port")
	}
	document.Ports.Probe = 45123
	compiler.SetClientSource(staticClientSource{document: document})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	decoded := decodeDocument(t, compiled.YAML)
	if !hasNamed(decoded["listeners"], clientprofile.ProbeGroup) || !hasNamed(decoded["proxy-groups"], clientprofile.ProbeGroup) {
		t.Fatalf("probe missing: listeners=%v", decoded["listeners"])
	}
	for _, entry := range listOf(decoded["listeners"]) {
		if entryName(entry) == clientprofile.ProbeGroup {
			listener := entry.(map[string]any)
			if listener["listen"] != "127.0.0.1" || listener["port"] != 45123 || listener["proxy"] != clientprofile.ProbeGroup {
				t.Fatalf("probe listener = %v", listener)
			}
		}
	}
	for _, name := range compiled.ClientGroups {
		if name == clientprofile.ProbeGroup {
			t.Fatal("the probe group must not be listed as a user group")
		}
	}
	found := false
	for _, endpoint := range compiled.Endpoints {
		found = found || (endpoint.ID == "client-probe" && endpoint.Port == 45123)
	}
	if !found {
		t.Fatalf("probe endpoint not checked: %+v", compiled.Endpoints)
	}
	document.Ports.Probe = document.Ports.Mixed
	compiler.SetClientSource(staticClientSource{document: document})
	if _, err := compiler.Compile(context.Background()); err == nil {
		t.Fatal("a probe port equal to the mixed port must fail")
	}
	document = clientTestDocument()
	document.Ports.Probe = 45124
	document.Config["proxy-groups"] = append(document.Config["proxy-groups"].([]any), map[string]any{"name": clientprofile.ProbeGroup, "type": "select", "proxies": []any{"DIRECT"}})
	compiler.SetClientSource(staticClientSource{document: document})
	var compileErr *clientprofile.CompileError
	if _, err := compiler.Compile(context.Background()); !errors.As(err, &compileErr) || compileErr.Code != "name_conflict" {
		t.Fatalf("profile group named %s: %v", clientprofile.ProbeGroup, err)
	}
}

func hasNamed(list any, name string) bool {
	for _, entry := range listOf(list) {
		if entryName(entry) == name {
			return true
		}
	}
	return false
}

func TestClientGroupTypeUsesConfigSpelling(t *testing.T) {
	for runtime, want := range map[string]string{"Selector": "select", "URLTest": "url-test", "Fallback": "fallback", "LoadBalance": "load-balance", "Relay": "relay"} {
		if got := clientGroupType(runtime); got != want {
			t.Fatalf("clientGroupType(%q) = %q, want %q", runtime, got, want)
		}
	}
}
