//go:build unix

package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/HengXin666/hx-pxy/internal/benchfixture"
	"github.com/HengXin666/hx-pxy/internal/clientprofile"
	"github.com/HengXin666/hx-pxy/internal/dataplane/mihomo"
	"github.com/HengXin666/hx-pxy/internal/secret"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// fixtureDataplane answers ClientGroups by decoding the fixture's
// `GET /proxies` bytes, as the Mihomo manager does after the read, and moves
// one delay on every ProxyDelay, as a URL test does.
type fixtureDataplane struct {
	clientDataplane
	answers [2][]byte
	version atomic.Int64
	reads   atomic.Int64
}

func (d *fixtureDataplane) ClientGroups(context.Context) ([]clientprofile.Group, error) {
	d.reads.Add(1)
	var payload mihomo.ClientProxies
	body := d.answers[d.version.Load()%2]
	if err := json.NewDecoder(io.LimitReader(bytes.NewReader(body), 32<<20)).Decode(&payload); err != nil {
		return nil, err
	}
	return payload.Groups(benchfixture.GroupNames()), nil
}

func (d *fixtureDataplane) ProxyDelay(context.Context, string, string, time.Duration) (int, error) {
	d.version.Add(1)
	return 7, nil
}

func cpuTime() time.Duration {
	var usage syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &usage)
	return time.Duration(usage.Utime.Nano() + usage.Stime.Nano())
}

// Issue #159: one URL test result with three event streams open (two
// groups.delta, one groups) on 6739 nodes in 17 groups. ns/op is the time
// until every stream has its event; reads/op counts Mihomo reads, cpu-ms/op
// the process CPU (daemon and the three readers).
func BenchmarkGroupsChangeThreeStreams7kNodes(b *testing.B) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	database, err := store.Open(ctx, filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer database.Close()
	box, err := secret.New(make([]byte, 32))
	if err != nil {
		b.Fatal(err)
	}
	dataplane := &fixtureDataplane{answers: [2][]byte{benchfixture.Proxies(1), benchfixture.Proxies(2)}}
	service, err := clientprofile.NewService(database, box, clientprofile.WithDataplane(dataplane))
	if err != nil {
		b.Fatal(err)
	}
	server, err := NewServer(&stubBundleService{}, slog.New(slog.NewTextHandler(io.Discard, nil)), WithClient(service, testClientToken))
	if err != nil {
		b.Fatal(err)
	}
	testServer := httptest.NewServer(server.Handler())
	defer testServer.Close()
	events := make(chan string, 16)
	for _, topic := range []string{"groups.delta", "groups.delta", "groups"} {
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, testServer.URL+"/api/v1/client/events?topics="+topic, nil)
		request.Header.Set("Authorization", "Bearer "+testClientToken)
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			b.Fatal(err)
		}
		defer response.Body.Close()
		go func() {
			lines := bufio.NewScanner(response.Body)
			lines.Buffer(make([]byte, 0, 1<<20), 16<<20)
			for lines.Scan() {
				if name, isEvent := strings.CutPrefix(lines.Text(), "event: "); isEvent && strings.HasPrefix(name, "groups") {
					events <- name
				}
			}
		}()
	}
	for range 2 {
		<-events // the groups.delta snapshots
	}
	reads := dataplane.reads.Load()
	b.ReportAllocs()
	b.ResetTimer()
	cpu := cpuTime()
	for range b.N {
		if _, err := service.ProxyDelay(ctx, benchfixture.NodeName(0), clientprofile.DelayRequest{}); err != nil {
			b.Fatal(err)
		}
		for range 3 {
			select {
			case <-events:
			case <-time.After(10 * time.Second):
				b.Fatal("a stream got no groups event")
			}
		}
	}
	b.StopTimer()
	b.ReportMetric(float64(cpuTime()-cpu)/float64(time.Millisecond)/float64(b.N), "cpu-ms/op")
	b.ReportMetric(float64(dataplane.reads.Load()-reads)/float64(b.N), "reads/op")
}
