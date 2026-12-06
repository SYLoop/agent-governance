package plane

import (
	"context"
	"errors"
	"time"

	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/audit"
	"github.com/yansigit/agent-governance/services/policy"
	"github.com/yansigit/agent-governance/services/store"
)

// Postgres reads and writes the control-plane database.
type Postgres struct {
	DB *store.DB
}

// NewPostgres wraps a store opened as the application role.
func NewPostgres(db *store.DB) *Postgres {
	return &Postgres{DB: db}
}

func (p *Postgres) ListEndpoints(ctx context.Context, tenantID string) ([]registry.Endpoint, error) {
	got, err := p.DB.ListEndpoints(ctx, tenantID)
	if err != nil {
		return nil, mapStore(err)
	}
	if got == nil {
		got = []registry.Endpoint{}
	}
	return got, nil
}

func (p *Postgres) ListHarnesses(ctx context.Context, tenantID, endpointID string) ([]registry.HarnessInstance, error) {
	if _, err := p.DB.GetEndpoint(ctx, tenantID, endpointID); err != nil {
		return nil, mapStore(err)
	}
	got, err := p.DB.ListHarnesses(ctx, tenantID, endpointID)
	if err != nil {
		return nil, mapStore(err)
	}
	if got == nil {
		got = []registry.HarnessInstance{}
	}
	return got, nil
}

func (p *Postgres) ListPolicies(ctx context.Context, tenantID string) ([]Policy, error) {
	got, err := p.DB.ListPolicies(ctx, tenantID)
	if err != nil {
		return nil, mapStore(err)
	}
	out := make([]Policy, 0, len(got))
	for _, rec := range got {
		out = append(out, policyFrom(rec))
	}
	return out, nil
}

func (p *Postgres) GetPolicy(ctx context.Context, tenantID, policyID string) (Policy, []Version, error) {
	rec, err := p.DB.GetPolicy(ctx, tenantID, policyID)
	if err != nil {
		return Policy{}, nil, mapStore(err)
	}
	vers, err := p.DB.ListPolicyVersions(ctx, tenantID, policyID)
	if err != nil {
		return Policy{}, nil, mapStore(err)
	}
	out := make([]Version, 0, len(vers))
	for _, v := range vers {
		out = append(out, versionFrom(v))
	}
	return policyFrom(rec), out, nil
}

func (p *Postgres) CreatePolicy(ctx context.Context, tenantID, actor, name string, doc policy.Document, at time.Time) (Policy, Version, error) {
	rec, ver, err := p.DB.CreatePolicy(ctx, tenantID, actor, name, doc, at)
	if err != nil {
		return Policy{}, Version{}, mapStore(err)
	}
	return policyFrom(rec), versionFrom(ver), nil
}

func (p *Postgres) AddPolicyVersion(ctx context.Context, tenantID, actor, policyID string, doc policy.Document, at time.Time) (Version, error) {
	ver, err := p.DB.AddPolicyVersion(ctx, tenantID, actor, policyID, doc, at)
	if err != nil {
		return Version{}, mapStore(err)
	}
	return versionFrom(ver), nil
}

func (p *Postgres) ListAudit(ctx context.Context, tenantID string, f AuditFilter) ([]audit.Entry, error) {
	got, err := p.DB.ListAudit(ctx, tenantID, store.AuditFilter{
		Actor:         f.Actor,
		Action:        f.Action,
		Target:        f.Target,
		SinceUnixNano: f.SinceUnixNano,
		UntilUnixNano: f.UntilUnixNano,
		Limit:         f.Limit,
	})
	if err != nil {
		return nil, mapStore(err)
	}
	if got == nil {
		got = []audit.Entry{}
	}
	return got, nil
}

func (p *Postgres) VerifyAudit(ctx context.Context, tenantID string) error {
	return mapStore(p.DB.VerifyAudit(ctx, tenantID))
}

func (p *Postgres) ExportAudit(ctx context.Context, tenantID, actor, format string, at time.Time) ([]byte, audit.Proof, error) {
	body, proof, err := p.DB.ExportAudit(ctx, tenantID, actor, format, at)
	return body, proof, mapStore(err)
}

func (p *Postgres) AppendAudit(ctx context.Context, tenantID, actor, action, target string, payload []byte, at time.Time) error {
	return mapStore(p.DB.Append(ctx, tenantID, actor, action, target, payload, at))
}

func policyFrom(rec store.PolicyRecord) Policy {
	return Policy{
		ID: rec.ID, TenantID: rec.TenantID, Name: rec.Name, CreatedBy: rec.CreatedBy,
		CreatedAt: rec.CreatedAt, LatestVersion: rec.LatestVersion,
	}
}

func versionFrom(rec store.VersionRecord) Version {
	return Version{
		ID: rec.ID, PolicyID: rec.PolicyID, Version: rec.Version, Document: rec.Document,
		CreatedBy: rec.CreatedBy, CreatedAt: rec.CreatedAt,
	}
}

func mapStore(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	case errors.Is(err, store.ErrConflict):
		return ErrConflict
	case errors.Is(err, store.ErrInvalid):
		return ErrInvalid
	default:
		return err
	}
}
