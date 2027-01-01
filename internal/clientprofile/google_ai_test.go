package clientprofile

import (
	"context"
	"errors"
	"testing"
)

// A settings document written before the switch existed routes Google AI.
func TestRouteGoogleAIDefaultsOnForOlderSettings(t *testing.T) {
	service, _, database := newTestService(t)
	ctx := context.Background()
	if err := database.SetMetadata(ctx, SettingsMetadataKey, `{"mode":"rule","ports":{"mixed":7897}}`); err != nil {
		t.Fatal(err)
	}
	status, err := service.Status(ctx)
	if err != nil || !status.RouteGoogleAI {
		t.Fatalf("status = %+v, %v; a document without routeGoogleAI reads true", status, err)
	}
}

func TestSetRouteGoogleAIReachesTheDocument(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	if err := service.SetRouteGoogleAI(ctx, false, nil); err != nil {
		t.Fatal(err)
	}
	status, err := service.Status(ctx)
	if err != nil || status.RouteGoogleAI {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if len(dataplane.applied) == 0 || dataplane.applied[len(dataplane.applied)-1].RouteGoogleAI {
		t.Fatalf("applied = %d documents, want the last with the route off", len(dataplane.applied))
	}
	if err := service.SetRouteGoogleAI(ctx, true, nil); err != nil {
		t.Fatal(err)
	}
	if last := dataplane.applied[len(dataplane.applied)-1]; !last.RouteGoogleAI {
		t.Fatal("route turned on but the applied document has it off")
	}
	stale := service.Revision() - 1
	if err := service.SetRouteGoogleAI(ctx, false, &stale); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale revision: %v, want conflict", err)
	}
}
