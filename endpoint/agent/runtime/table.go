package runtime

import (
	"sync"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
)

// LocalSession is a harness session this agent process is tracking.
// Stopping a real harness process is a later component. This table is the
// session the kill switch stops and the gate that blocks a new one.
type LocalSession struct {
	ID        string     `json:"id"`
	Family    string     `json:"family"`
	State     string     `json:"state"`
	StartedAt time.Time  `json:"started_at"`
	StoppedAt *time.Time `json:"stopped_at,omitempty"`
}

// Table is the in-memory session list plus the local kill block.
// A local block ignores a snapshot from before the local stop. A later
// snapshot that does not contain the block clears it, including when the
// switch was released before this process ever observed it.
type Table struct {
	mu       sync.Mutex
	sessions map[string]*LocalSession

	tenant          bool
	endpoint        bool
	pendingTenant   bool
	pendingEnd      bool
	seenTenant      bool
	seenEnd         bool
	pendingTenantAt time.Time
	pendingEndAt    time.Time
	confirmedTenant time.Time
	confirmedEnd    time.Time
}

// NewTable returns an empty table.
func NewTable() *Table {
	return &Table{sessions: map[string]*LocalSession{}}
}

// Blocked reports the effective tenant and endpoint blocks.
func (t *Table) Blocked() (tenant bool, endpoint bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.tenant || t.pendingTenant, t.endpoint || t.pendingEnd
}

// BlockLocal engages a block before the control plane has confirmed it.
func (t *Table) BlockLocal(scope string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch scope {
	case control.ScopeTenant:
		t.pendingTenant = true
		t.seenTenant = false
		t.pendingTenantAt = time.Now().UTC()
	case control.ScopeEndpoint:
		t.pendingEnd = true
		t.seenEnd = false
		t.pendingEndAt = time.Now().UTC()
	}
}

// Apply merges one control-plane snapshot.
func (t *Table) Apply(serverTenant, serverEndpoint bool, asOf time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.applyOne(&t.tenant, &t.pendingTenant, &t.seenTenant, &t.pendingTenantAt, &t.confirmedTenant, serverTenant, asOf)
	t.applyOne(&t.endpoint, &t.pendingEnd, &t.seenEnd, &t.pendingEndAt, &t.confirmedEnd, serverEndpoint, asOf)
}

func (t *Table) applyOne(flag, pending, seen *bool, pendingAt, confirmed *time.Time, server bool, asOf time.Time) {
	if server {
		*seen = true
		*pending = false
		*flag = true
		if !asOf.IsZero() {
			*confirmed = asOf
		}
		return
	}
	if asOf.IsZero() {
		return
	}
	if *pending && !*seen {
		if asOf.Before(*pendingAt) {
			*flag = false
			return
		}
		*pending = false
		*flag = false
		return
	}
	if *seen && asOf.Before(*confirmed) {
		return
	}
	*pending = false
	*flag = false
}

// Start tracks a running session. It fails when a block is in effect.
func (t *Table) Start(id, family string, at time.Time) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.tenant || t.pendingTenant || t.endpoint || t.pendingEnd {
		return ErrBlocked
	}
	t.sessions[id] = &LocalSession{ID: id, Family: family, State: control.StateRunning, StartedAt: at}
	return nil
}

// Stop marks one running session killed. It reports whether that session was running.
func (t *Table) Stop(id string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	s, ok := t.sessions[id]
	if !ok || s.State != control.StateRunning {
		return false
	}
	t.kill(s, now)
	return true
}

// StopAll marks every running session killed and returns their ids.
func (t *Table) StopAll(now time.Time) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var ids []string
	for _, s := range t.sessions {
		if s.State != control.StateRunning {
			continue
		}
		t.kill(s, now)
		ids = append(ids, s.ID)
	}
	return ids
}

func (t *Table) kill(s *LocalSession, now time.Time) {
	s.State = control.StateKilled
	stopped := now
	s.StoppedAt = &stopped
}

// List returns a copy of the sessions.
func (t *Table) List() []LocalSession {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]LocalSession, 0, len(t.sessions))
	for _, s := range t.sessions {
		out = append(out, *s)
	}
	return out
}
