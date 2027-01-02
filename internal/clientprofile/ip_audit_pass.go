package clientprofile

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/HengXin666/hx-pxy/internal/ipaudit"
	"github.com/HengXin666/hx-pxy/internal/store"
)

// One automatic pass: every due node is traced (one request) to learn its
// exit; exits are audited once each, new exits first, then exits a node
// moved to, then exits whose report expired; a node whose exit already has
// a report inside the cadence costs only its trace

const (
	autoTraceTimeout = 5 * time.Second
	autoFlushEvery   = 200
	// autoTracesPerMinute caps traces across every slot, so a 7000-node
	// first pass spreads over about an hour instead of a burst
	autoTracesPerMinute = 120
)

// autoTraceSpacing is the gap between two traces; tests shorten it
var autoTraceSpacing = time.Minute / autoTracesPerMinute

// Exit priorities, most urgent first
const (
	exitNew = iota
	exitChanged
	exitExpired
	exitPriorities
)

// IPAutoPass counts one pass. CacheHits are nodes whose exit had a report
// from before the pass; Shared are nodes riding an exit audited in the pass
type IPAutoPass struct {
	StartedAt   time.Time  `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
	Nodes       int        `json:"nodes"`
	Traced      int        `json:"traced"`
	TraceFailed int        `json:"traceFailed"`
	UniqueExits int        `json:"uniqueExits"`
	Audited     int        `json:"audited"`
	AuditFailed int        `json:"auditFailed"`
	CacheHits   int        `json:"cacheHits"`
	Shared      int        `json:"shared"`
}

type exitState int

const (
	exitDeciding exitState = iota
	exitQueued
	exitRunning
	exitDone
	exitFailed
)

type exitEntry struct {
	nodes   []string
	state   exitState
	summary *store.ClientIPAuditRecord
	// hit: the report predates the pass
	hit bool
}

type passJob struct {
	node string // a trace when set
	ip   string // an audit otherwise
}

type autoPass struct {
	mu      sync.Mutex
	cond    *sync.Cond
	every   time.Duration
	traces  []string
	queue   [exitPriorities][]string
	exits   map[string]*exitEntry
	busy    int
	stored  map[string]store.ClientIPAuditRecord
	pending []store.ClientIPAuditRecord
	stats   IPAutoPass
}

func newAutoPass(nodes []string, stored map[string]store.ClientIPAuditRecord, every time.Duration, now time.Time) *autoPass {
	pass := &autoPass{every: every, traces: nodes, exits: map[string]*exitEntry{}, stored: stored,
		stats: IPAutoPass{StartedAt: now, Nodes: len(nodes)}}
	pass.cond = sync.NewCond(&pass.mu)
	return pass
}

// next hands out audits before traces and blocks while running jobs may
// still queue an audit; false once nothing is left
func (p *autoPass) next(ctx context.Context) (passJob, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for ctx.Err() == nil {
		for priority := range p.queue {
			if queue := p.queue[priority]; len(queue) > 0 {
				p.queue[priority] = queue[1:]
				p.busy++
				p.exits[queue[0]].state = exitRunning
				return passJob{ip: queue[0]}, true
			}
		}
		if len(p.traces) > 0 {
			node := p.traces[0]
			p.traces = p.traces[1:]
			p.busy++
			return passJob{node: node}, true
		}
		if p.busy == 0 {
			return passJob{}, false
		}
		p.cond.Wait()
	}
	return passJob{}, false
}

func (p *autoPass) done() {
	p.mu.Lock()
	p.busy--
	p.mu.Unlock()
	p.cond.Broadcast()
}

// runAutoPass works the pass on every slot and stores what it learned
func (s *Service) runAutoPass(ctx context.Context, ports []int, pass *autoPass, keys ipaudit.Keys) {
	stop := context.AfterFunc(ctx, pass.cond.Broadcast)
	defer stop()
	var workers sync.WaitGroup
	for index, port := range ports {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for {
				if err := s.waitIdle(ctx); err != nil {
					return
				}
				job, ok := pass.next(ctx)
				if !ok {
					return
				}
				if job.node != "" {
					s.autoTrace(ctx, pass, index, port, job.node)
				} else {
					s.autoAudit(ctx, pass, index, port, job.ip, keys)
				}
				pass.done()
				s.flushPass(ctx, pass, autoFlushEvery)
			}
		}()
	}
	workers.Wait()
	s.flushPass(context.WithoutCancel(ctx), pass, 1)
	finished := s.now().UTC()
	pass.mu.Lock()
	pass.stats.FinishedAt = &finished
	pass.mu.Unlock()
}

func (s *Service) autoTrace(ctx context.Context, pass *autoPass, index, port int, node string) {
	runner := s.ipAudit
	ip, err := func() (string, error) {
		if err := runner.auditor.Limits.Wait(ctx, "trace", autoTraceSpacing); err != nil {
			return "", err
		}
		fetch, closeIdle, err := s.slotFetcher(ctx, index, port, node)
		if err != nil {
			return "", err
		}
		defer closeIdle()
		traceCtx, cancel := context.WithTimeout(ctx, autoTraceTimeout)
		defer cancel()
		return runner.auditor.Trace(traceCtx, fetch)
	}()
	runner.noteTraced(node, s.now())
	pass.mu.Lock()
	defer pass.mu.Unlock()
	pass.stats.Traced++
	if err != nil {
		pass.stats.TraceFailed++
		return
	}
	entry, known := pass.exits[ip]
	if known {
		entry.nodes = append(entry.nodes, node)
		if entry.state == exitDone {
			pass.attach(entry, ip, node)
		}
		return
	}
	entry = &exitEntry{nodes: []string{node}}
	pass.exits[ip] = entry
	pass.stats.UniqueExits++
	pass.mu.Unlock()
	report, fresh := s.freshExit(ctx, ip, pass.every)
	pass.mu.Lock()
	if fresh {
		entry.state, entry.hit = exitDone, true
		summary := summaryOf(report)
		entry.summary = &summary
		for _, attached := range entry.nodes {
			pass.attach(entry, ip, attached)
		}
		return
	}
	priority := exitExpired
	if !report.OK() {
		priority = exitNew
	} else if previous, ok := pass.stored[node]; ok && previous.ExitIP != ip {
		priority = exitChanged
	}
	entry.state = exitQueued
	pass.queue[priority] = append(pass.queue[priority], ip)
	pass.cond.Broadcast()
}

// freshExit is ip's report when one stands inside every: the auditor's
// cache first, then the store
func (s *Service) freshExit(ctx context.Context, ip string, every time.Duration) (ipaudit.Report, bool) {
	runner := s.ipAudit
	report, ok := runner.auditor.Cache.Peek(ip)
	if !ok {
		record, err := runner.store.GetClientIPExit(ctx, ip)
		if err == nil && json.Unmarshal([]byte(record.Report), &report) == nil {
			ok = true
			runner.auditor.Cache.Put(report, s.now())
		}
	}
	return report, ok && report.OK() && s.now().Sub(report.CheckedAt) < every
}

func (s *Service) autoAudit(ctx context.Context, pass *autoPass, index, port int, ip string, keys ipaudit.Keys) {
	pass.mu.Lock()
	entry := pass.exits[ip]
	node := entry.nodes[0]
	pass.mu.Unlock()
	report, err := func() (ipaudit.Report, error) {
		fetch, closeIdle, err := s.slotFetcher(ctx, index, port, node)
		if err != nil {
			return ipaudit.Report{}, err
		}
		defer closeIdle()
		report := s.ipAudit.auditor.AuditExit(ctx, fetch, ip, ipaudit.Options{Fresh: true, Keys: keys})
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		if len(report.Findings) == 0 {
			return report, errors.New("no source answered")
		}
		return report, s.saveExit(ctx, report)
	}()
	pass.mu.Lock()
	defer pass.mu.Unlock()
	if err != nil {
		entry.state = exitFailed
		pass.stats.AuditFailed++
		s.logger.Debug("ip audit of an exit failed", "component", "ipaudit", "node", node, "error", err)
		return
	}
	pass.stats.Audited++
	summary := summaryOf(report)
	entry.state, entry.summary = exitDone, &summary
	for _, attached := range entry.nodes {
		pass.attach(entry, ip, attached)
	}
}

// attach records node on a judged exit; pass.mu is held
func (p *autoPass) attach(entry *exitEntry, ip, node string) {
	if entry.hit {
		p.stats.CacheHits++
	} else if node != entry.nodes[0] {
		p.stats.Shared++
	}
	summary := *entry.summary
	summary.Node = node
	if previous, ok := p.stored[node]; ok && sameSummary(previous, summary) {
		return
	}
	p.stored[node] = summary
	p.pending = append(p.pending, summary)
}

func sameSummary(a, b store.ClientIPAuditRecord) bool {
	if a.ExitIP != b.ExitIP || a.Grade != b.Grade || a.Type != b.Type || a.Score != b.Score ||
		!a.CheckedAt.Equal(b.CheckedAt) || len(a.Tags) != len(b.Tags) {
		return false
	}
	for i := range a.Tags {
		if a.Tags[i] != b.Tags[i] {
			return false
		}
	}
	return true
}

func (s *Service) flushPass(ctx context.Context, pass *autoPass, atLeast int) {
	pass.mu.Lock()
	if len(pass.pending) < atLeast || len(pass.pending) == 0 {
		pass.mu.Unlock()
		return
	}
	batch := pass.pending
	pass.pending = nil
	pass.mu.Unlock()
	if err := s.ipAudit.store.PutClientIPAudits(ctx, batch); err != nil {
		s.logger.Warn("store ip audit summaries failed", "component", "ipaudit", "error", err)
		return
	}
	s.ipAudit.classesDirty.Store(true)
}

// summaryOf is the node row of a report; the full report lives on its exit
func summaryOf(report ipaudit.Report) store.ClientIPAuditRecord {
	tags := make([]string, 0, len(report.Tags))
	for _, tag := range report.Tags {
		tags = append(tags, string(tag))
	}
	return store.ClientIPAuditRecord{ExitIP: report.IP, Type: string(report.Type.Type), Grade: string(report.Quality.Grade),
		Score: report.Quality.Score, Tags: tags, Country: report.Country, Origin: string(report.Type.Origin), CheckedAt: report.CheckedAt}
}

func (s *Service) saveExit(ctx context.Context, report ipaudit.Report) error {
	body, err := json.Marshal(report)
	if err != nil {
		return err
	}
	return s.ipAudit.store.PutClientIPExit(ctx, store.ClientIPExitRecord{ExitIP: report.IP, Report: string(body), CheckedAt: report.CheckedAt})
}

// dueNodes are the leaves not traced inside every: never traced first,
// then the longest ago
func (r *ipAuditRunner) dueNodes(leaves []string, every time.Duration, now time.Time) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	due := []string{}
	for _, node := range leaves {
		if at, ok := r.traced[node]; !ok || now.Sub(at) >= every {
			due = append(due, node)
		}
	}
	sort.SliceStable(due, func(i, j int) bool { return r.traced[due[i]].Before(r.traced[due[j]]) })
	return due
}

func (r *ipAuditRunner) noteTraced(node string, at time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.traced[node] = at
}
