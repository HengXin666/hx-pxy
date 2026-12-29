package clientprofile

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/benchfixture"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

type fixtureFetcher struct{ content []byte }

func (f fixtureFetcher) Fetch(context.Context, string) (Fetched, error) {
	return Fetched{Content: f.content}, nil
}

// Issue #159: refreshing the active 6739-node, 17-group subscription
// without the download: parse, store, compose and validate.
func BenchmarkRefreshProfile7kNodes(b *testing.B) {
	ctx := context.Background()
	database, err := store.Open(ctx, filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		b.Fatal(err)
	}
	dataplane := newFakeDataplane()
	service, err := NewService(database, box, WithDataplane(dataplane), WithFetcher(fixtureFetcher{content: benchfixture.Profile()}))
	if err != nil {
		b.Fatal(err)
	}
	dataplane.service = service
	view, err := service.CreateProfile(ctx, CreateProfileRequest{Name: "sub", Type: "remote", URL: "https://example.com/sub"}, nil)
	if err != nil {
		b.Fatal(err)
	}
	if err := service.ActivateProfile(ctx, view.ID, nil); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		dataplane.mu.Lock()
		dataplane.validated = nil // the fake keeps every document it validated
		dataplane.mu.Unlock()
		refreshed, err := service.RefreshProfile(ctx, view.ID, nil)
		if err != nil || refreshed.LastError != "" {
			b.Fatalf("RefreshProfile() lastError = %q, error = %v", refreshed.LastError, err)
		}
		dataplane.mu.Lock()
		composed := len(dataplane.validated)
		dataplane.mu.Unlock()
		if composed != 1 {
			b.Fatalf("validated %d documents, want the refreshed one composed", composed)
		}
	}
}
