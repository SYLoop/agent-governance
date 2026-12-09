package governance

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/SYProds/agent-governance/federation/subgraph"
)

// Resolver adapts the control-plane API. It owns no data.
type Resolver struct {
	ControlPlane subgraph.Upstream
}

// Wire shapes of the control-plane API (contracts/registry, services/audit).
type cpEndpoint struct {
	ID              string    `json:"id"`
	Hostname        string    `json:"hostname"`
	OS              string    `json:"os"`
	EndpointVersion string    `json:"endpoint_version"`
	EnrolledAt      time.Time `json:"enrolled_at"`
	LastSeenAt      time.Time `json:"last_seen_at"`
}

type cpHarness struct {
	ID           string    `json:"id"`
	Family       string    `json:"family"`
	Version      string    `json:"version"`
	DiscoveredAt time.Time `json:"discovered_at"`
}

type cpAudit struct {
	ID         string `json:"id"`
	ChainSeq   int64  `json:"chain_seq"`
	TSUnixNano int64  `json:"ts_unix_nano"`
	Actor      string `json:"actor"`
	Action     string `json:"action"`
}

func toEndpoint(e cpEndpoint) *AgentEndpoint {
	return &AgentEndpoint{
		ID: e.ID, Hostname: e.Hostname, Os: e.OS, Version: e.EndpointVersion,
		EnrolledAt: e.EnrolledAt.UTC().Format(time.RFC3339), LastSeenAt: e.LastSeenAt.UTC().Format(time.RFC3339),
	}
}

// get calls the control plane as the caller's tenant. The tenant header comes
// only from the verified token, never from a GraphQL argument.
func (r *Resolver) get(ctx context.Context, roles []string, path string, dst any) (bool, error) {
	c, err := subgraph.Caller(ctx, roles)
	if err != nil {
		return false, err
	}
	p := fmt.Sprintf("/v1/tenants/%s%s", url.PathEscape(c.TenantID), path)
	return r.ControlPlane.Get(ctx, p, map[string]string{"X-Tenant-ID": c.TenantID, "X-Actor": c.Subject}, dst)
}

func (r *Resolver) find(ctx context.Context, id string) (*AgentEndpoint, error) {
	var e cpEndpoint
	found, err := r.get(ctx, subgraph.AnyRole, "/endpoints/"+url.PathEscape(id), &e)
	if err != nil || !found {
		return nil, err
	}
	return toEndpoint(e), nil
}
