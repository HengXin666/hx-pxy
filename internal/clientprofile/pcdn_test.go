package clientprofile

import (
	"context"
	"errors"
	"testing"
)

// A settings document written before the switch existed blocks PCDN.
func TestBlockPCDNDefaultsOnForOlderSettings(t *testing.T) {
	service, _, database := newTestService(t)
	ctx := context.Background()
	if err := database.SetMetadata(ctx, SettingsMetadataKey, `{"mode":"rule","ports":{"mixed":7897}}`); err != nil {
		t.Fatal(err)
	}
	status, err := service.Status(ctx)
	if err != nil || !status.BlockPCDN {
		t.Fatalf("status = %+v, %v; a document without blockPCDN reads true", status, err)
	}
}

func TestSetBlockPCDNReachesTheDocument(t *testing.T) {
	service, dataplane, _ := newTestService(t)
	ctx := context.Background()
	if err := service.SetBlockPCDN(ctx, false, nil); err != nil {
		t.Fatal(err)
	}
	status, err := service.Status(ctx)
	if err != nil || status.BlockPCDN {
		t.Fatalf("status = %+v, %v", status, err)
	}
	if len(dataplane.applied) == 0 || dataplane.applied[len(dataplane.applied)-1].BlockPCDN {
		t.Fatalf("applied = %d documents, want the last with the block off", len(dataplane.applied))
	}
	if err := service.SetBlockPCDN(ctx, true, nil); err != nil {
		t.Fatal(err)
	}
	if last := dataplane.applied[len(dataplane.applied)-1]; !last.BlockPCDN {
		t.Fatal("block turned on but the applied document has it off")
	}
	stale := service.Revision() - 1
	if err := service.SetBlockPCDN(ctx, false, &stale); !errors.Is(err, ErrRevisionConflict) {
		t.Fatalf("stale revision: %v, want conflict", err)
	}
}
