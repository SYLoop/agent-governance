package plane

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/audit"
	"github.com/yansigit/agent-governance/services/policy"
)

// Memory is an in-memory control plane. Data is keyed by tenant.
type Memory struct {
	mu        sync.Mutex
	endpoints map[string][]registry.Endpoint
	harnesses map[string][]registry.HarnessInstance
	policies  map[string][]storedPolicy
	chains    map[string][]audit.Entry
}

type storedPolicy struct {
	Policy
	versions []Version
}

// NewMemory returns an empty plane.
func NewMemory() *Memory {
	return &Memory{
		endpoints: map[string][]registry.Endpoint{},
		harnesses: map[string][]registry.HarnessInstance{},
		policies:  map[string][]storedPolicy{},
		chains:    map[string][]audit.Entry{},
	}
}

// AddEndpoint stores an endpoint under its TenantID.
func (m *Memory) AddEndpoint(ep registry.Endpoint) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.endpoints[ep.TenantID] = append(m.endpoints[ep.TenantID], ep)
}

// AddHarness stores a harness under its TenantID.
func (m *Memory) AddHarness(h registry.HarnessInstance) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.harnesses[h.TenantID] = append(m.harnesses[h.TenantID], h)
}

// TamperFirst rewrites the first payload without updating the hash.
func (m *Memory) TamperFirst(tenantID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	chain := m.chains[tenantID]
	if len(chain) == 0 {
		return ErrNotFound
	}
	chain[0].Payload = []byte(`{"tampered":true}`)
	m.chains[tenantID] = chain
	return nil
}

func (m *Memory) ListEndpoints(ctx context.Context, tenantID string) ([]registry.Endpoint, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]registry.Endpoint(nil), m.endpoints[tenantID]...)
	if out == nil {
		out = []registry.Endpoint{}
	}
	return out, nil
}

func (m *Memory) ListHarnesses(ctx context.Context, tenantID, endpointID string) ([]registry.HarnessInstance, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	for _, ep := range m.endpoints[tenantID] {
		if ep.ID == endpointID {
			found = true
			break
		}
	}
	if !found {
		return nil, ErrNotFound
	}
	var out []registry.HarnessInstance
	for _, h := range m.harnesses[tenantID] {
		if h.EndpointID == endpointID {
			out = append(out, h)
		}
	}
	if out == nil {
		out = []registry.HarnessInstance{}
	}
	return out, nil
}

func (m *Memory) ListPolicies(ctx context.Context, tenantID string) ([]Policy, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()
	src := m.policies[tenantID]
	out := make([]Policy, 0, len(src))
	for _, p := range src {
		out = append(out, p.Policy)
	}
	return out, nil
}

func (m *Memory) GetPolicy(ctx context.Context, tenantID, policyID string) (Policy, []Version, error) {
	_ = ctx
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.policies[tenantID] {
		if p.ID == policyID {
			return p.Policy, append([]Version(nil), p.versions...), nil
		}
	}
	return Policy{}, nil, ErrNotFound
}

func (m *Memory) CreatePolicy(ctx context.Context, tenantID, actor, name string, doc policy.Document, at time.Time) (Policy, Version, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return Policy{}, Version{}, ErrInvalid
	}
	if err := policy.Validate(doc); err != nil {
		return Policy{}, Version{}, ErrInvalid
	}
	actor = cleanActor(actor)
	at = at.UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range m.policies[tenantID] {
		if p.Name == name {
			return Policy{}, Version{}, ErrConflict
		}
	}
	id := newID()
	rec := Policy{ID: id, TenantID: tenantID, Name: name, CreatedBy: actor, CreatedAt: at, LatestVersion: 1}
	ver := Version{ID: newID(), PolicyID: id, Version: 1, Document: doc, CreatedBy: actor, CreatedAt: at}
	m.policies[tenantID] = append(m.policies[tenantID], storedPolicy{Policy: rec, versions: []Version{ver}})
	if err := m.appendLocked(tenantID, actor, "policy.create", id, map[string]any{"name": name, "version": 1}, at); err != nil {
		return Policy{}, Version{}, err
	}
	return rec, ver, nil
}

func (m *Memory) AddPolicyVersion(ctx context.Context, tenantID, actor, policyID string, doc policy.Document, at time.Time) (Version, error) {
	if err := policy.Validate(doc); err != nil {
		return Version{}, ErrInvalid
	}
	actor = cleanActor(actor)
	at = at.UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.policies[tenantID]
	for i := range list {
		if list[i].ID != policyID {
			continue
		}
		next := list[i].LatestVersion + 1
		ver := Version{ID: newID(), PolicyID: policyID, Version: next, Document: doc, CreatedBy: actor, CreatedAt: at}
		list[i].versions = append(list[i].versions, ver)
		list[i].LatestVersion = next
		m.policies[tenantID] = list
		if err := m.appendLocked(tenantID, actor, "policy.version", policyID, map[string]any{"version": next}, at); err != nil {
			return Version{}, err
		}
		return ver, nil
	}
	return Version{}, ErrNotFound
}

func (m *Memory) ListAudit(ctx context.Context, tenantID string, f AuditFilter) ([]audit.Entry, error) {
	_ = ctx
	if f.Limit <= 0 || f.Limit > 10000 {
		f.Limit = 1000
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []audit.Entry
	for _, e := range m.chains[tenantID] {
		if f.Actor != "" && e.Actor != f.Actor {
			continue
		}
		if f.Action != "" && e.Action != f.Action {
			continue
		}
		if f.Target != "" && e.Target != f.Target {
			continue
		}
		if f.SinceUnixNano > 0 && e.TSUnixNano < f.SinceUnixNano {
			continue
		}
		if f.UntilUnixNano > 0 && e.TSUnixNano > f.UntilUnixNano {
			continue
		}
		out = append(out, e)
		if len(out) >= f.Limit {
			break
		}
	}
	if out == nil {
		out = []audit.Entry{}
	}
	return out, nil
}

func (m *Memory) VerifyAudit(ctx context.Context, tenantID string) error {
	_ = ctx
	m.mu.Lock()
	entries := append([]audit.Entry(nil), m.chains[tenantID]...)
	m.mu.Unlock()
	return audit.Verify(entries)
}

func (m *Memory) ExportAudit(ctx context.Context, tenantID, actor, format string, at time.Time) ([]byte, audit.Proof, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "jsonl"
	}
	if format != "jsonl" && format != "csv" {
		return nil, audit.Proof{}, ErrInvalid
	}
	actor = cleanActor(actor)
	at = at.UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	entries := append([]audit.Entry(nil), m.chains[tenantID]...)
	var (
		body  []byte
		proof audit.Proof
		err   error
	)
	if format == "csv" {
		body, proof, err = audit.ExportCSV(entries)
	} else {
		body, proof, err = audit.ExportJSONL(entries)
	}
	if err != nil {
		return nil, audit.Proof{}, err
	}
	if err := m.appendLocked(tenantID, actor, "audit.export", tenantID, map[string]any{
		"format": format, "count": proof.Count, "head": proof.HeadHash,
	}, at); err != nil {
		return nil, audit.Proof{}, err
	}
	return body, proof, nil
}

func (m *Memory) AppendAudit(ctx context.Context, tenantID, actor, action, target string, payload []byte, at time.Time) error {
	_ = ctx
	actor = cleanActor(actor)
	action = strings.TrimSpace(action)
	target = strings.TrimSpace(target)
	if action == "" || target == "" || !json.Valid(payload) {
		return ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.appendLocked(tenantID, actor, action, target, json.RawMessage(payload), at)
}

func (m *Memory) appendLocked(tenantID, actor, action, target string, payload any, at time.Time) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	prev := audit.GenesisPrev
	seq := int64(1)
	if chain := m.chains[tenantID]; len(chain) > 0 {
		prev = chain[len(chain)-1].Hash
		seq = chain[len(chain)-1].ChainSeq + 1
	}
	entry, err := audit.Seal(tenantID, seq, prev, audit.Input{
		Actor:      actor,
		Action:     action,
		Target:     target,
		Payload:    raw,
		TSUnixNano: at.UTC().UnixNano(),
	})
	if err != nil {
		return err
	}
	m.chains[tenantID] = append(m.chains[tenantID], entry)
	return nil
}

func cleanActor(actor string) string {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return "system"
	}
	return actor
}
