package mihomo

import (
	"context"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

func TestCompileAddsAuditSlotsAndMihomoLoadsThem(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	document := clientTestDocument()
	document.Ports.Audit = clientprofile.AuditPorts{45201, 45202, 45203, 45204}
	compiler.SetClientSource(staticClientSource{document: document})
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	decoded := decodeDocument(t, compiled.YAML)
	for index, port := range document.Ports.Audit {
		name := clientprofile.AuditGroup(index)
		if !hasNamed(decoded["proxy-groups"], name) {
			t.Fatalf("slot group %s missing", name)
		}
		found := false
		for _, entry := range listOf(decoded["listeners"]) {
			if listener, ok := entry.(map[string]any); ok && entryName(entry) == name {
				found = listener["port"] == port && listener["proxy"] == name && listener["listen"] == "127.0.0.1"
			}
		}
		if !found {
			t.Fatalf("slot listener %s on %d missing: %v", name, port, decoded["listeners"])
		}
	}
	for _, name := range compiled.ClientGroups {
		if strings.HasPrefix(name, clientprofile.AuditGroupPrefix) {
			t.Fatalf("slot group %s must not be a user group", name)
		}
	}
	validateWithMihomo(t, compiled.YAML)

	document.Ports.Audit = clientprofile.AuditPorts{document.Ports.Mixed, 45202, 45203, 45204}
	compiler.SetClientSource(staticClientSource{document: document})
	if _, err := compiler.Compile(context.Background()); err == nil {
		t.Fatal("a slot port equal to the mixed port must fail")
	}
}
