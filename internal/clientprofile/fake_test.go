package clientprofile

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// fakeDataplane records what the service asked of the data plane and
// composes the service's own document on apply, like the real compiler.
type fakeDataplane struct {
	mu         sync.Mutex
	service    *Service
	applies    int
	validated  []Document
	applied    []Document
	applyErr   error
	validate   func(Document) error
	selections map[string]string
	tun        TUNAvailability
}

func newFakeDataplane() *fakeDataplane {
	return &fakeDataplane{selections: map[string]string{}, tun: TUNAvailability{Available: true}}
}

func (f *fakeDataplane) ApplyClient(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.applies++
	if f.applyErr != nil {
		return f.applyErr
	}
	document, err := f.service.ClientDocument(ctx)
	if err != nil {
		return err
	}
	f.applied = append(f.applied, document)
	return nil
}

func (f *fakeDataplane) ValidateClient(_ context.Context, document Document) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.validated = append(f.validated, document)
	if f.validate != nil {
		return f.validate(document)
	}
	return nil
}

func (f *fakeDataplane) ClientStatus() DataplaneStatus {
	return DataplaneStatus{Running: true, Version: "test"}
}
func (f *fakeDataplane) TUNAvailability(context.Context) TUNAvailability {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tun
}

func (f *fakeDataplane) ClientGroups(context.Context) ([]Group, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.applied) == 0 {
		return nil, nil
	}
	last := f.applied[len(f.applied)-1]
	groups := make([]Group, 0)
	for _, entry := range asList(last.Config["proxy-groups"]) {
		name := itemName(entry)
		groups = append(groups, Group{Name: name, Type: "select", Now: f.selections[name]})
	}
	return groups, nil
}

func (f *fakeDataplane) SelectProxy(_ context.Context, group, proxy string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.selections[group] = proxy
	return nil
}

func (f *fakeDataplane) GroupDelay(context.Context, string, string, time.Duration) (map[string]int, error) {
	return map[string]int{}, nil
}
func (f *fakeDataplane) ProxyDelay(context.Context, string, string, time.Duration) (int, error) {
	return 42, nil
}
func (f *fakeDataplane) Connections(context.Context) (ConnectionsSnapshot, error) {
	return ConnectionsSnapshot{}, nil
}
func (f *fakeDataplane) CloseConnection(context.Context, string) error { return nil }
func (f *fakeDataplane) CloseConnections(context.Context) error        { return nil }
func (f *fakeDataplane) ClientRules(context.Context) ([]Rule, error)   { return nil, nil }

func newTestService(t *testing.T, options ...Option) (*Service, *fakeDataplane, *store.Store) {
	t.Helper()
	database, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	dataplane := newFakeDataplane()
	service, err := NewService(database, box, append([]Option{WithDataplane(dataplane)}, options...)...)
	if err != nil {
		t.Fatal(err)
	}
	dataplane.service = service
	return service, dataplane, database
}
