package main

import (
	"testing"

	"github.com/HengXin666/hx-pxy/internal/store"
)

func TestSchemaInfoTakesTheMigratedOrNewerVersion(t *testing.T) {
	// fresh or older database: the store saw it before migrating, current is after
	if got := schemaInfo(46, store.SchemaState{Version: 40, Supported: 46}); got.Version != 46 || got.Supported != 46 || got.CompatFrom != 0 {
		t.Fatalf("migrated = %+v", got)
	}
	// newer database (read-only safe mode): never migrated, its own version stays
	if got := schemaInfo(46, store.SchemaState{Version: 48, Supported: 46, Newer: true}); got.Version != 48 {
		t.Fatalf("newer = %+v", got)
	}
}
