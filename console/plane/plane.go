package plane

import (
	"context"
	"errors"
	"time"

	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/audit"
	"github.com/yansigit/agent-governance/services/policy"
)

var (
	// ErrNotFound is a missing row in the caller's tenant.
	ErrNotFound = errors.New("not found")
	// ErrConflict is a unique collision inside the tenant.
	ErrConflict = errors.New("conflict")
	// ErrInvalid is a rejected document, name, or export format.
	ErrInvalid = errors.New("invalid")
)

// Policy is one logical policy. Versions are immutable.
type Policy struct {
	ID            string    `json:"id"`
	TenantID      string    `json:"tenant_id"`
	Name          string    `json:"name"`
	CreatedBy     string    `json:"created_by"`
	CreatedAt     time.Time `json:"created_at"`
	LatestVersion int       `json:"latest_version"`
}

// Version is one stored policy document.
type Version struct {
	ID        string          `json:"id"`
	PolicyID  string          `json:"policy_id"`
	Version   int             `json:"version"`
	Document  policy.Document `json:"document"`
	CreatedBy string          `json:"created_by"`
	CreatedAt time.Time       `json:"created_at"`
}

// AuditFilter selects a slice of one tenant's chain. Zero times are unbounded.
type AuditFilter struct {
	Actor         string
	Action        string
	Target        string
	SinceUnixNano int64
	UntilUnixNano int64
	Limit         int
}

// Backend is the control-plane data the console reads and writes.
type Backend interface {
	ListEndpoints(ctx context.Context, tenantID string) ([]registry.Endpoint, error)
	ListHarnesses(ctx context.Context, tenantID, endpointID string) ([]registry.HarnessInstance, error)
	ListPolicies(ctx context.Context, tenantID string) ([]Policy, error)
	GetPolicy(ctx context.Context, tenantID, policyID string) (Policy, []Version, error)
	CreatePolicy(ctx context.Context, tenantID, actor, name string, doc policy.Document, at time.Time) (Policy, Version, error)
	AddPolicyVersion(ctx context.Context, tenantID, actor, policyID string, doc policy.Document, at time.Time) (Version, error)
	ListAudit(ctx context.Context, tenantID string, f AuditFilter) ([]audit.Entry, error)
	VerifyAudit(ctx context.Context, tenantID string) error
	ExportAudit(ctx context.Context, tenantID, actor, format string, at time.Time) ([]byte, audit.Proof, error)
	AppendAudit(ctx context.Context, tenantID, actor, action, target string, payload []byte, at time.Time) error
}
