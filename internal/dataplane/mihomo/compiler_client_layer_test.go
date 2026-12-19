package mihomo

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// A server profile with HX_PXY_CLIENT_LAYER=1 merges the client layer into
// the server document; see compiler_client.go compileServing.

func TestOptionalClientLayerMergesWithServerDocument(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: clientTestDocument()})
	compiler.SetClientOptional(true)
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if compiled.ClientLayerError != "" {
		t.Fatalf("no conflict, yet the layer was left out: %s", compiled.ClientLayerError)
	}
	document := decodeDocument(t, compiled.YAML)
	if chainProxyByName(t, document, "香港01") == nil || chainProxyByName(t, document, nodeProxyName("aaaaaaaaaaaaaaaaaaaa")) == nil {
		t.Fatal("server and profile proxies must share one document")
	}
	if strings.Join(compiled.ClientGroups, "|") != "节点选择" {
		t.Fatalf("client groups = %v", compiled.ClientGroups)
	}
}

func TestOptionalClientLayerConflictKeepsServerDocument(t *testing.T) {
	conflicting := clientprofile.Document{Config: map[string]any{
		"proxy-groups": []any{map[string]any{"name": "hx-exit", "type": "select", "proxies": []any{"DIRECT"}}},
	}}
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(staticClientSource{document: conflicting})

	// Required layer (client profile): the compile fails with name_conflict.
	_, err = compiler.Compile(context.Background())
	var compileErr *clientprofile.CompileError
	if !errors.As(err, &compileErr) || compileErr.Code != "name_conflict" {
		t.Fatalf("required layer: err = %v, want name_conflict", err)
	}

	// Optional layer: the server document compiles exactly as without a
	// client source, and the reason names the conflict.
	compiler.SetClientOptional(true)
	compiled, err := compiler.Compile(context.Background())
	if err != nil {
		t.Fatalf("optional layer must not fail the server document: %v", err)
	}
	if !strings.Contains(compiled.ClientLayerError, "name_conflict") || !strings.Contains(compiled.ClientLayerError, "hx-exit") {
		t.Fatalf("ClientLayerError = %q", compiled.ClientLayerError)
	}
	rules := toStringList(decodeDocument(t, compiled.YAML)["rules"])
	if strings.Join(rules, "|") != "IN-TYPE,TUN,hx-exit|MATCH,DIRECT" || compiled.ClientGroups != nil {
		t.Fatalf("fallback is not the server document: rules = %v", rules)
	}

	// Validating a client change still reports the conflict.
	if _, err := compiler.compileWith(context.Background(), EntryHub{}, &conflicting); !errors.As(err, &compileErr) {
		t.Fatalf("validation of a conflicting change: err = %v", err)
	}
}

type failingClientSource struct{}

func (failingClientSource) ClientDocument(context.Context) (clientprofile.Document, error) {
	return clientprofile.Document{}, errors.New("profile store unreadable")
}

func TestOptionalClientLayerSourceFailureKeepsServerDocument(t *testing.T) {
	compiler, err := NewCompiler(clientTestRepository(t), plaintextCipher{})
	if err != nil {
		t.Fatal(err)
	}
	compiler.SetClientSource(failingClientSource{})
	compiler.SetClientOptional(true)
	compiled, err := compiler.Compile(context.Background())
	if err != nil || !strings.Contains(compiled.ClientLayerError, "unreadable") {
		t.Fatalf("compiled = %q, err = %v", compiled.ClientLayerError, err)
	}
}
