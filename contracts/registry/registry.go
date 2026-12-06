package registry

import (
	"context"
	"time"
)

// Tenant is one customer of the control plane.
type Tenant struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Plan          string    `json:"plan"`
	RetentionDays int       `json:"retention_days"`
	CreatedAt     time.Time `json:"created_at"`
}

// User is a person inside a tenant. Role is a contracts/rbac value.
type User struct {
	ID         string    `json:"id"`
	TenantID   string    `json:"tenant_id"`
	Email      string    `json:"email"`
	Role       string    `json:"role"`
	IDPSubject string    `json:"idp_subject,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

// Endpoint is an enrolled developer machine.
type Endpoint struct {
	ID              string    `json:"id"`
	TenantID        string    `json:"tenant_id"`
	UserID          string    `json:"user_id,omitempty"`
	TeamID          string    `json:"team_id,omitempty"`
	Hostname        string    `json:"hostname"`
	OS              string    `json:"os"`
	EndpointVersion string    `json:"endpoint_version"`
	EnrolledAt      time.Time `json:"enrolled_at"`
	LastSeenAt      time.Time `json:"last_seen_at"`
}

// NewEndpoint is the enrolment request.
type NewEndpoint struct {
	UserID          string `json:"user_id,omitempty"`
	TeamID          string `json:"team_id,omitempty"`
	Hostname        string `json:"hostname"`
	OS              string `json:"os"`
	EndpointVersion string `json:"endpoint_version"`
}

// HarnessInstance is one coding-agent install on an endpoint.
// Family is the canonical contracts/harness id (alias "cursor" is stored as "grok").
type HarnessInstance struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"tenant_id"`
	EndpointID   string    `json:"endpoint_id"`
	Family       string    `json:"family"`
	Version      string    `json:"version"`
	ConfigHash   string    `json:"config_hash"`
	DiscoveredAt time.Time `json:"discovered_at"`
}

// HarnessInput is one row of an inventory report.
type HarnessInput struct {
	Family     string `json:"family"`
	Version    string `json:"version"`
	ConfigHash string `json:"config_hash"`
}

// InventorySink is the registry method the endpoint inventory component calls.
// Discovery of binaries and MCP servers is not implemented here.
type InventorySink interface {
	ReportHarnesses(ctx context.Context, tenantID, actor, endpointID string, found []HarnessInput, at time.Time) ([]HarnessInstance, error)
}
