package mihomo

// R15 (issue #51, #77): Apply and every supervisor round hold m.mu for
// seconds (compile, `mihomo -t`, hot reload, readiness wait, rollback). The
// reads the desktop UI polls must not queue behind that, so they read a
// snapshot published each time m.mu is released instead of taking m.mu.
//
// Fields NewManager fixes and nothing reassigns afterwards are read without
// any lock: binary, available, version (resolveBinary runs only in
// NewManager), externalProcess, controllerSocket, runtimeDir, activePath,
// candidate, previous, logPath, stopMarker, compiler (the pointer).

// runtimeView is what the UI reads see of the Manager: the Status and the
// parts of the accepted document they need. The lastCompiled slices are
// shared, not copied: lastCompiled is only ever replaced (or its Endpoints
// swapped for a fresh slice), never written in place, and readers copy
// before appending.
type runtimeView struct {
	status            Status
	endpoints         []Endpoint
	sharedMembers     []SharedMember
	clientGroups      []string
	egressGroups      []string
	clientRuleSources []string
	// tunDevice and tunWithheld are the accepted document's TUN facts (R13).
	tunDevice   string
	tunWithheld string
}

// publishLocked stores a deep copy of the current state as the snapshot.
// Callers hold m.mu (or own m exclusively, as in NewManager).
func (m *Manager) publishLocked() {
	view := &runtimeView{
		status:            m.status,
		endpoints:         m.lastCompiled.Endpoints,
		sharedMembers:     m.lastCompiled.SharedMembers,
		clientGroups:      m.lastCompiled.ClientGroups,
		egressGroups:      m.lastCompiled.ClientEgressGroups,
		clientRuleSources: m.lastCompiled.ClientRuleSources,
		tunDevice:         m.lastCompiled.TUNDevice,
		tunWithheld:       m.lastCompiled.TUNWithheld,
	}
	view.status.ActiveListeners = append([]Endpoint(nil), m.status.ActiveListeners...)
	view.status.Conflicts = append([]PortConflict(nil), m.status.Conflicts...)
	view.status.DrainingPIDs = append([]int(nil), m.status.DrainingPIDs...)
	if m.status.LastApplyAt != nil {
		at := *m.status.LastApplyAt
		view.status.LastApplyAt = &at
	}
	m.view.Store(view)
}

// unlock publishes the snapshot and releases m.mu. Every path that locks
// m.mu outside tests releases it through here, so no change to m.status
// stays unpublished.
func (m *Manager) unlock() {
	m.publishLocked()
	m.mu.Unlock()
}

// currentView returns the state the UI reads and whether a Mihomo of ours
// is serving. When m.mu is free it refreshes the process first (noticing an
// exited child or, for a systemd data plane, a dead socket) exactly as the
// locked reads did before R15; while Apply or the supervisor holds m.mu it
// returns the last published snapshot without waiting.
func (m *Manager) currentView() (*runtimeView, bool) {
	if m.mu.TryLock() {
		m.refreshProcessLocked()
		running := m.isRunningLocked() && m.status.Running
		m.unlock()
		return m.view.Load(), running
	}
	view := m.view.Load()
	if view == nil {
		return &runtimeView{}, false
	}
	return view, view.status.Running
}

// runningSocket returns the controller socket of the serving data plane, or
// ErrNotRunning.
func (m *Manager) runningSocket() (string, error) {
	if _, running := m.currentView(); !running {
		return "", ErrNotRunning
	}
	return m.controllerSocket, nil
}

// Status returns the data plane state without waiting for an Apply or a
// supervisor round in progress; during one it is the state before it.
func (m *Manager) Status() Status {
	view, _ := m.currentView()
	result := view.status
	result.ActiveListeners = append([]Endpoint(nil), view.status.ActiveListeners...)
	result.Conflicts = append([]PortConflict(nil), view.status.Conflicts...)
	result.DrainingPIDs = append([]int(nil), view.status.DrainingPIDs...)
	return result
}
