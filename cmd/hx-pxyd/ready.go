package main

import (
	"github.com/HengXin666/hx-pxy/internal/api"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
)

// dataplaneStatus is the part of the Mihomo manager /health/ready reads.
type dataplaneStatus interface{ Status() mihomo.Status }

// dataplaneReadiness feeds /health/ready (R13): state "idle" is a document
// that serves nothing, so the data plane is not expected to run; any other
// state ("running", "failed") expects a running process.
func dataplaneReadiness(manager dataplaneStatus) api.DataplaneReadiness {
	return func() (serving, running bool) {
		status := manager.Status()
		return status.State != "idle", status.Running
	}
}
