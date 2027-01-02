package clientprofile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// 出口 IP 验货 (docs/IP_QUALITY.md): audit nodes through the probe listener,
// one batch at a time, and keep each node's report so groups can be built
// from its tags

const (
	// IPAuditConcurrency is how many nodes a batch audits at once. The probe
	// is one hidden select group, so nodes take turns on it; the sources of
	// one node run in parallel (ipaudit.DefaultParallel)
	IPAuditConcurrency = 1
	// MaxIPAuditNodes bounds one batch
	MaxIPAuditNodes        = 500
	ipAuditKeysMetadataKey = "client_ip_audit_keys"
	ipAuditKeysAAD         = "client-ip-audit-keys"
	probeWaitStep          = 300 * time.Millisecond
)

// ErrIPAuditBusy is a second batch while one runs
var ErrIPAuditBusy = errors.New("ip_audit_busy")

// IPAuditStore keeps the reports (internal/store)
type IPAuditStore interface {
	PutClientIPAudit(context.Context, store.ClientIPAuditRecord) error
	ListClientIPAudits(context.Context) ([]store.ClientIPAuditRecord, error)
	GetClientIPAudit(context.Context, string) (store.ClientIPAuditRecord, error)
	PutClientIPAudits(context.Context, []store.ClientIPAuditRecord) error
	PutClientIPExit(context.Context, store.ClientIPExitRecord) error
	GetClientIPExit(context.Context, string) (store.ClientIPExitRecord, error)
}

// WithIPAuditStore turns the IP audit on
func WithIPAuditStore(records IPAuditStore) Option {
	return func(s *Service) { s.ipAudit = newIPAuditRunner(ipaudit.NewAuditor(), records) }
}

func newIPAuditRunner(auditor *ipaudit.Auditor, records IPAuditStore) *ipAuditRunner {
	runner := &ipAuditRunner{auditor: auditor, store: records, traced: map[string]time.Time{}}
	runner.auto.wake = make(chan struct{}, 1)
	return runner
}

// IPAuditRequest is POST /ip-audit/runs: a group's leaf proxies, named
// proxies, or both
type IPAuditRequest struct {
	Group   string   `json:"group,omitempty"`
	Proxies []string `json:"proxies,omitempty"`
	Fresh   bool     `json:"fresh,omitempty"`
}

// IPAuditNode is one node's progress inside a run
type IPAuditNode struct {
	Node  string `json:"node"`
	State string `json:"state"` // pending | running | done | failed
	Type  string `json:"type,omitempty"`
	Grade string `json:"grade,omitempty"`
	Error string `json:"error,omitempty"`
}

// IPAuditRun is a batch and where it stands
type IPAuditRun struct {
	ID         string        `json:"id"`
	State      string        `json:"state"` // running | done | canceled
	Total      int           `json:"total"`
	Done       int           `json:"done"`
	StartedAt  time.Time     `json:"startedAt"`
	FinishedAt *time.Time    `json:"finishedAt,omitempty"`
	Nodes      []IPAuditNode `json:"nodes"`
}

// IPAuditSummary is one stored report without its findings; Classes are
// the automatic groups the node is in
type IPAuditSummary struct {
	Node      string          `json:"node"`
	ExitIP    string          `json:"exitIp"`
	Type      string          `json:"type"`
	Grade     string          `json:"grade"`
	Score     int             `json:"score"`
	Tags      []string        `json:"tags"`
	Country   string          `json:"country"`
	Origin    string          `json:"origin"`
	Band      ipaudit.Band    `json:"band"`
	Classes   []ipaudit.Class `json:"classes"`
	CheckedAt time.Time       `json:"checkedAt"`
}

// IPAuditKeyState says which optional keys are set; keys are write-only
type IPAuditKeyState map[string]bool

type ipAuditRunner struct {
	auditor *ipaudit.Auditor
	store   IPAuditStore
	mu      sync.Mutex
	run     *IPAuditRun
	cancel  context.CancelFunc
	done    chan struct{}
	// the automatic audit (ip_audit_auto.go): its loop, the last trace of
	// each node, and the class groups the last compile added
	auto         autoLoop
	traced       map[string]time.Time
	classes      classSnapshot
	classesDirty atomic.Bool
}

func (s *Service) requireIPAudit() error {
	if s.ipAudit == nil {
		return fmt.Errorf("%w: ip audit is not available", ErrInvalid)
	}
	return s.requireDataplane()
}

// StartIPAudit starts a batch in the background and returns it
/*
出口 IP 验货单: 类型与质量分开裁决, 每条发现带来源与时间, 经节点探测
.agents/notes/implemented/feature/2026-12-29-ip-quality.md
*/
func (s *Service) StartIPAudit(ctx context.Context, request IPAuditRequest) (IPAuditRun, error) {
	if err := s.requireIPAudit(); err != nil {
		return IPAuditRun{}, err
	}
	nodes, err := s.auditTargets(ctx, request)
	if err != nil {
		return IPAuditRun{}, err
	}
	keys, err := s.ipAuditKeys(ctx)
	if err != nil {
		return IPAuditRun{}, err
	}
	runner := s.ipAudit
	runner.mu.Lock()
	defer runner.mu.Unlock()
	if runner.run != nil && runner.run.State == "running" {
		return IPAuditRun{}, ErrIPAuditBusy
	}
	run := &IPAuditRun{ID: newProfileID(), State: "running", Total: len(nodes), StartedAt: s.now().UTC()}
	for _, node := range nodes {
		run.Nodes = append(run.Nodes, IPAuditNode{Node: node, State: "pending"})
	}
	runContext, cancel := context.WithCancel(context.Background())
	runner.run, runner.cancel, runner.done = run, cancel, make(chan struct{})
	go s.runIPAudit(runContext, run, keys, request.Fresh, runner.done)
	return cloneRun(run), nil
}

func (s *Service) runIPAudit(ctx context.Context, run *IPAuditRun, keys ipaudit.Keys, fresh bool, done chan struct{}) {
	defer close(done)
	runner := s.ipAudit
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range IPAuditConcurrency {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for index := range jobs {
				s.auditOne(ctx, run, index, keys, fresh)
			}
		}()
	}
	for index := range run.Nodes {
		select {
		case jobs <- index:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
	}
	close(jobs)
	workers.Wait()
	s.rebuildClassGroups(context.WithoutCancel(ctx))
	runner.mu.Lock()
	defer runner.mu.Unlock()
	finished := s.now().UTC()
	run.FinishedAt = &finished
	run.State = "done"
	if ctx.Err() != nil {
		run.State = "canceled"
	}
	runner.cancel()
}

func (s *Service) auditOne(ctx context.Context, run *IPAuditRun, index int, keys ipaudit.Keys, fresh bool) {
	runner := s.ipAudit
	update := func(change func(*IPAuditNode)) {
		runner.mu.Lock()
		defer runner.mu.Unlock()
		change(&run.Nodes[index])
	}
	node := run.Nodes[index].Node
	update(func(entry *IPAuditNode) { entry.State = "running" })
	report, err := s.auditNode(ctx, node, keys, fresh)
	if err == nil {
		err = s.saveIPAudit(ctx, node, report)
	}
	update(func(entry *IPAuditNode) {
		run.Done++
		if err != nil {
			entry.State, entry.Error = "failed", err.Error()
			return
		}
		entry.State, entry.Type, entry.Grade = "done", string(report.Type.Type), string(report.Quality.Grade)
	})
}

// auditNode takes the probe for one node, waiting while a latency or speed
// test holds it
func (s *Service) auditNode(ctx context.Context, node string, keys ipaudit.Keys, fresh bool) (ipaudit.Report, error) {
	release, err := s.waitProbe(ctx)
	if err != nil {
		return ipaudit.Report{}, err
	}
	defer release()
	client, closeIdle, err := s.probeClient(ctx, node, 0)
	if err != nil {
		return ipaudit.Report{}, err
	}
	defer closeIdle()
	report := s.ipAudit.auditor.Audit(ctx, ipaudit.NewHTTPFetcher(client.Transport), ipaudit.Options{Fresh: fresh, Keys: keys})
	if ctx.Err() != nil {
		return ipaudit.Report{}, ctx.Err()
	}
	if !report.OK() {
		return report, fmt.Errorf("no exit ip through %q", node)
	}
	return report, nil
}

func (s *Service) waitProbe(ctx context.Context) (func(), error) {
	for {
		release, err := s.acquireProbe()
		if err == nil {
			return release, nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(probeWaitStep):
		}
	}
}

// saveIPAudit stores the report on its exit and the node's summary
func (s *Service) saveIPAudit(ctx context.Context, node string, report ipaudit.Report) error {
	if !report.Cached {
		if err := s.saveExit(ctx, report); err != nil {
			return err
		}
	}
	summary := summaryOf(report)
	summary.Node = node
	if err := s.ipAudit.store.PutClientIPAudit(ctx, summary); err != nil {
		return err
	}
	s.ipAudit.classesDirty.Store(true)
	return nil
}

// auditTargets expands the request to unique leaf proxies
func (s *Service) auditTargets(ctx context.Context, request IPAuditRequest) ([]string, error) {
	groups, err := s.dataplane.ClientGroups(ctx)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]Group, len(groups))
	for _, group := range groups {
		byName[group.Name] = group
	}
	seen := map[string]bool{}
	nodes := []string{}
	var add func(name string, depth int)
	add = func(name string, depth int) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] || builtinProxy(name) || depth > 16 {
			return
		}
		seen[name] = true
		if group, isGroup := byName[name]; isGroup {
			for _, member := range group.All {
				add(member.Name, depth+1)
			}
			return
		}
		nodes = append(nodes, name)
	}
	if request.Group != "" {
		if _, ok := byName[request.Group]; !ok {
			return nil, fmt.Errorf("%w: group %q not found", ErrNotFound, request.Group)
		}
		add(request.Group, 0)
	}
	for _, proxy := range request.Proxies {
		add(proxy, 0)
	}
	switch {
	case len(nodes) == 0:
		return nil, fmt.Errorf("%w: no proxies to audit", ErrInvalid)
	case len(nodes) > MaxIPAuditNodes:
		return nil, fmt.Errorf("%w: %d proxies, at most %d per run", ErrInvalid, len(nodes), MaxIPAuditNodes)
	}
	return nodes, nil
}

func builtinProxy(name string) bool {
	switch strings.ToUpper(name) {
	case "DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE", "GLOBAL":
		return true
	}
	return false
}

// IPAuditRun reports the current or last batch
func (s *Service) IPAuditRun(id string) (IPAuditRun, error) {
	if s.ipAudit == nil {
		return IPAuditRun{}, ErrNotFound
	}
	s.ipAudit.mu.Lock()
	defer s.ipAudit.mu.Unlock()
	if s.ipAudit.run == nil || (id != "" && id != "current" && s.ipAudit.run.ID != id) {
		return IPAuditRun{}, ErrNotFound
	}
	return cloneRun(s.ipAudit.run), nil
}

// CancelIPAudit stops the running batch; finished nodes keep their reports
func (s *Service) CancelIPAudit(id string) (IPAuditRun, error) {
	run, err := s.IPAuditRun(id)
	if err != nil {
		return run, err
	}
	s.ipAudit.mu.Lock()
	cancel, done := s.ipAudit.cancel, s.ipAudit.done
	s.ipAudit.mu.Unlock()
	cancel()
	<-done
	return s.IPAuditRun(run.ID)
}

func (s *Service) stopIPAudit() {
	if s.ipAudit == nil {
		return
	}
	s.stopAutoAudit()
	s.ipAudit.mu.Lock()
	cancel, done := s.ipAudit.cancel, s.ipAudit.done
	s.ipAudit.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

func cloneRun(run *IPAuditRun) IPAuditRun {
	copied := *run
	copied.Nodes = append([]IPAuditNode{}, run.Nodes...)
	return copied
}

// IPAudits lists stored summaries, only those carrying tag, and in class,
// when set
func (s *Service) IPAudits(ctx context.Context, tag, class string) ([]IPAuditSummary, error) {
	if s.ipAudit == nil {
		return []IPAuditSummary{}, nil
	}
	records, err := s.ipAudit.store.ListClientIPAudits(ctx)
	if err != nil {
		return nil, err
	}
	summaries := []IPAuditSummary{}
	for _, record := range records {
		if tag != "" && !containsString(record.Tags, tag) {
			continue
		}
		classes := recordClasses(record)
		if class != "" && !containsClass(classes, ipaudit.Class(class)) {
			continue
		}
		summaries = append(summaries, IPAuditSummary{Node: record.Node, ExitIP: record.ExitIP, Type: record.Type,
			Grade: record.Grade, Score: record.Score, Tags: record.Tags, Country: record.Country, Origin: record.Origin,
			Band: recordBand(record), Classes: classes, CheckedAt: record.CheckedAt})
	}
	return summaries, nil
}

// IPAuditReport is one node's full 验货单
func (s *Service) IPAuditReport(ctx context.Context, node string) (ipaudit.Report, error) {
	if s.ipAudit == nil {
		return ipaudit.Report{}, ErrNotFound
	}
	record, err := s.ipAudit.store.GetClientIPAudit(ctx, node)
	if errors.Is(err, store.ErrNotFound) {
		return ipaudit.Report{}, ErrNotFound
	}
	if err != nil {
		return ipaudit.Report{}, err
	}
	var report ipaudit.Report
	if err := json.Unmarshal([]byte(record.Report), &report); err != nil {
		return ipaudit.Report{}, fmt.Errorf("decode stored report: %w", err)
	}
	return report, nil
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func containsClass(classes []ipaudit.Class, want ipaudit.Class) bool {
	for _, class := range classes {
		if class == want {
			return true
		}
	}
	return false
}
