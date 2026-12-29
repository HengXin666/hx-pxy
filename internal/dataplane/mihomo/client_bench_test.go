package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"reflect"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/benchfixture"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
)

// Issue #159: what one ClientGroups call costs after the bytes arrive, with
// the decoder controllerCall uses.
func BenchmarkClientGroupsDecode7kNodes(b *testing.B) {
	body := benchfixture.Proxies(1)
	order := benchfixture.GroupNames()
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		var payload ClientProxies
		if err := json.NewDecoder(io.LimitReader(bytes.NewReader(body), 32<<20)).Decode(&payload); err != nil {
			b.Fatal(err)
		}
		if groups := payload.Groups(order); len(groups) != benchfixture.Groups+1 {
			b.Fatalf("groups = %d", len(groups))
		}
	}
}

// Issue #159: the client compile of a 6739-node, 17-group profile.
func BenchmarkCompileClient7kNodes(b *testing.B) {
	document, err := clientprofile.Compose(context.Background(), clientprofile.ComposeInput{ProfileName: "bench", Content: benchfixture.Profile()})
	if err != nil {
		b.Fatal(err)
	}
	compiler, err := NewCompiler(benchmarkCompilerRepository{}, benchmarkCipher{})
	if err != nil {
		b.Fatal(err)
	}
	compiler.setControllerSocket("/tmp/hx-benchmark.sock")
	compiler.SetClientSource(staticClientSource{document: document})
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		compiled, err := compiler.Compile(context.Background())
		if err != nil || compiled.ProxyCount != benchfixture.Nodes {
			b.Fatalf("Compile() proxies = %d, error = %v", compiled.ProxyCount, err)
		}
	}
}

// The fixture's GroupList is what decoding its Proxies answers, so the
// benchmarks of other packages measure the list hx-pxyd really builds.
func TestBenchFixtureGroupListMatchesDecode(t *testing.T) {
	var payload ClientProxies
	if err := json.Unmarshal(benchfixture.Proxies(3), &payload); err != nil {
		t.Fatal(err)
	}
	if got, want := payload.Groups(benchfixture.GroupNames()), benchfixture.GroupList(3); !reflect.DeepEqual(got, want) {
		t.Fatal("benchfixture.GroupList differs from the decoded Proxies")
	}
}
