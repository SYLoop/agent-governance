package catalog

import (
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/yansigit/agent-governance/contracts/inventory"
)

var (
	// ErrNotFound is a missing row in the caller's tenant.
	ErrNotFound = errors.New("not found")
	// ErrConflict means the hold was already decided.
	ErrConflict = errors.New("conflict")
	// ErrInvalid is a rejected report, decision, or kill scope.
	ErrInvalid = errors.New("invalid")
)

// MCPServer is one server from an inventory report.
type MCPServer struct {
	EndpointID   string `json:"endpoint_id"`
	FamilyID     string `json:"family_id"`
	Name         string `json:"name"`
	Transport    string `json:"transport"`
	CommandOrURL string `json:"command_or_url"`
	Scope        string `json:"scope"`
	ConfigPath   string `json:"config_path"`
	ToolsetHash  string `json:"toolset_hash,omitempty"`
	Disabled     bool   `json:"disabled"`
}

// Finding is one inventory finding, including a toolset change.
type Finding struct {
	EndpointID   string `json:"endpoint_id"`
	Kind         string `json:"kind"`
	FamilyID     string `json:"family_id,omitempty"`
	ServerName   string `json:"server_name,omitempty"`
	Message      string `json:"message,omitempty"`
	PreviousHash string `json:"previous_hash,omitempty"`
	CurrentHash  string `json:"current_hash,omitempty"`
}

// Approval is one hold waiting for an approver.
type Approval struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenant_id"`
	Summary      string    `json:"summary"`
	CommandClass string    `json:"command_class"`
	Repo         string    `json:"repo,omitempty"`
	RequestedBy  string    `json:"requested_by,omitempty"`
	Status       string    `json:"status"`
	Note         string    `json:"note,omitempty"`
	DecidedBy    string    `json:"decided_by,omitempty"`
	RequestedAt  time.Time `json:"requested_at"`
	DecidedAt    time.Time `json:"decided_at,omitempty"`
}

// KillState is the console's kill switch for one tenant.
// Engaged does not halt machines until the endpoint channel is merged.
type KillState struct {
	Engaged bool      `json:"engaged"`
	Scope   string    `json:"scope,omitempty"`
	ScopeID string    `json:"scope_id,omitempty"`
	Note    string    `json:"note,omitempty"`
	Actor   string    `json:"actor,omitempty"`
	At      time.Time `json:"at,omitempty"`
}

// Catalog is the in-process store for MCP rows, holds, and the kill switch.
type Catalog struct {
	mu        sync.Mutex
	servers   map[string][]MCPServer
	findings  map[string][]Finding
	approvals map[string][]Approval
	kills     map[string]KillState
}

// New returns an empty catalog.
func New() *Catalog {
	return &Catalog{
		servers:   map[string][]MCPServer{},
		findings:  map[string][]Finding{},
		approvals: map[string][]Approval{},
		kills:     map[string]KillState{},
	}
}

// Ingest stores MCP servers and findings from an inventory report.
// Rows are kept under tenantID. The report has no tenant of its own.
func (c *Catalog) Ingest(tenantID, endpointID string, report inventory.Report) error {
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(endpointID) == "" {
		return ErrInvalid
	}
	if report.SchemaVersion != inventory.SchemaVersion {
		return ErrInvalid
	}
	var servers []MCPServer
	for _, s := range report.MCPServers {
		servers = append(servers, MCPServer{
			EndpointID: endpointID, FamilyID: s.FamilyID, Name: s.Name, Transport: s.Transport,
			CommandOrURL: s.CommandOrURL, Scope: s.Scope, ConfigPath: s.ConfigPath,
			ToolsetHash: s.ToolsetHash, Disabled: s.Disabled,
		})
	}
	var findings []Finding
	for _, f := range report.Findings {
		findings = append(findings, Finding{
			EndpointID: endpointID, Kind: f.Kind, FamilyID: f.FamilyID, ServerName: f.ServerName,
			Message: f.Message, PreviousHash: f.PreviousHash, CurrentHash: f.CurrentHash,
		})
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.servers[tenantID] = append(c.servers[tenantID], servers...)
	c.findings[tenantID] = append(c.findings[tenantID], findings...)
	return nil
}

// Servers returns the tenant's MCP servers.
func (c *Catalog) Servers(tenantID string) []MCPServer {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]MCPServer(nil), c.servers[tenantID]...)
	if out == nil {
		out = []MCPServer{}
	}
	return out
}

// Findings returns the tenant's inventory findings.
func (c *Catalog) Findings(tenantID string) []Finding {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]Finding(nil), c.findings[tenantID]...)
	if out == nil {
		out = []Finding{}
	}
	return out
}

// Enqueue adds a pending hold. Endpoint enforcement stores holds as local
// files and does not call this queue. Tests and the demo seed call it directly.
func (c *Catalog) Enqueue(a Approval) (Approval, error) {
	if strings.TrimSpace(a.TenantID) == "" || strings.TrimSpace(a.Summary) == "" {
		return Approval{}, ErrInvalid
	}
	a.ID = newID()
	a.Status = "pending"
	if a.RequestedAt.IsZero() {
		a.RequestedAt = time.Now().UTC()
	}
	a.DecidedAt = time.Time{}
	a.DecidedBy = ""
	a.Note = ""
	c.mu.Lock()
	defer c.mu.Unlock()
	c.approvals[a.TenantID] = append(c.approvals[a.TenantID], a)
	return a, nil
}

// Approvals returns the tenant's holds, oldest first.
func (c *Catalog) Approvals(tenantID string) []Approval {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := append([]Approval(nil), c.approvals[tenantID]...)
	if out == nil {
		out = []Approval{}
	}
	return out
}

// Decide records approve or deny. A second decision conflicts.
func (c *Catalog) Decide(tenantID, id, decision, note, actor string, at time.Time) (Approval, error) {
	decision = strings.TrimSpace(decision)
	var status string
	switch decision {
	case "approve":
		status = "approved"
	case "deny":
		status = "denied"
	default:
		return Approval{}, ErrInvalid
	}
	note = strings.TrimSpace(note)
	if len(note) > 500 {
		return Approval{}, ErrInvalid
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	list := c.approvals[tenantID]
	for i := range list {
		if list[i].ID != id {
			continue
		}
		if list[i].Status != "pending" {
			return Approval{}, ErrConflict
		}
		list[i].Status = status
		list[i].Note = note
		list[i].DecidedBy = actor
		list[i].DecidedAt = at.UTC()
		c.approvals[tenantID] = list
		return list[i], nil
	}
	return Approval{}, ErrNotFound
}

// Kill returns the tenant's switch. The zero value is released.
func (c *Catalog) Kill(tenantID string) KillState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.kills[tenantID]
}

// SetKill stores the switch. Scope is tenant, user, or endpoint.
func (c *Catalog) SetKill(tenantID string, state KillState) (KillState, error) {
	switch state.Scope {
	case "tenant", "user", "endpoint":
	default:
		return KillState{}, ErrInvalid
	}
	if state.Scope != "tenant" && strings.TrimSpace(state.ScopeID) == "" {
		return KillState{}, ErrInvalid
	}
	if state.Scope == "tenant" && state.ScopeID == "" {
		state.ScopeID = tenantID
	}
	state.At = state.At.UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kills[tenantID] = state
	return state, nil
}
