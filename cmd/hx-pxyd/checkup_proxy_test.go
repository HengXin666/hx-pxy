package main

import (
	"context"
	"slices"
	"testing"

	"github.com/HengXin666/hx-pxy/internal/checkup"
	"github.com/HengXin666/hx-pxy/internal/envrepair"
	"github.com/HengXin666/hx-pxy/internal/sysproxy"
)

type fakeProxyReader envrepair.Facts

func (f fakeProxyReader) ProxyFacts(context.Context) envrepair.Facts { return envrepair.Facts(f) }

func TestCheckupProxyBackendsFromEnvRepair(t *testing.T) {
	reader := fakeProxyReader{
		Daemon: envrepair.Daemon{Ports: []int{17897}, PastPorts: envrepair.HistoricalPorts()},
		ProxyBackends: []envrepair.ProxyBackend{
			{Name: sysproxy.BackendKDE, Mode: sysproxy.ModeManual, Host: "127.0.0.1", Port: 17897},
			{Name: sysproxy.BackendGSettings, Mode: sysproxy.ModeManual, Host: "127.0.0.1", Port: 2334},
		},
		Listening: map[int]envrepair.Listener{17897: {PID: 9}},
	}
	got, err := proxyBackends{reader: reader}.ProxyBackends(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []checkup.ProxyBackendFact{
		{Name: "kde", Label: envrepair.BackendLabel("kde"), Mode: "manual", Host: "127.0.0.1", Port: 17897, Listening: true, Owner: checkup.ProxyOwnerHXPxy},
		{Name: "gsettings", Label: envrepair.BackendLabel("gsettings"), Mode: "manual", Host: "127.0.0.1", Port: 2334,
			Manual: "gsettings set org.gnome.system.proxy mode 'none'"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %+v", got)
	}
}
