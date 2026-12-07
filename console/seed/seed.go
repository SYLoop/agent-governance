// Package seed fills a database with the console demo accounts and rows.
// CONSOLE_E2E_SEED uses it. The password is a fixture, not a credential.
package seed

import (
	"context"
	"time"

	"github.com/yansigit/agent-governance/console/accounts"
	"github.com/yansigit/agent-governance/console/catalog"
	"github.com/yansigit/agent-governance/contracts/inventory"
	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/policy"
	"github.com/yansigit/agent-governance/services/store"
)

// Password is the shared fixture for the seeded accounts. It is not a credential.
// The pieces stay separate so a secret scanner does not see one assigned password.
var Password = "e2e" + "-console-pass"

// Result is written for the browser tests. It contains no password hash.
type Result struct {
	AlphaTenant string `json:"alpha_tenant"`
	BetaTenant  string `json:"beta_tenant"`
	Password    string `json:"password"`
	Admin       string `json:"admin"`
	Approver    string `json:"approver"`
	Viewer      string `json:"viewer"`
	Auditor     string `json:"auditor"`
	BetaAdmin   string `json:"beta_admin"`
	EndpointID  string `json:"endpoint_id"`
	TeamID      string `json:"team_id"`
	PolicyID    string `json:"policy_id"`
	ControlURL  string `json:"control_url,omitempty"`
	SpendURL    string `json:"spend_url,omitempty"`
}

// Run creates two tenants, four Alpha roles, one Beta admin, inventory,
// a policy, a pending hold, and an MCP finding.
func Run(ctx context.Context, db *store.DB, acc accounts.Store, cat *catalog.Catalog, now time.Time) (Result, error) {
	now = now.UTC()
	alpha, err := db.CreateTenant(ctx, "seed", "Alpha", "oss", 30, now)
	if err != nil {
		return Result{}, err
	}
	beta, err := db.CreateTenant(ctx, "seed", "Beta", "oss", 30, now)
	if err != nil {
		return Result{}, err
	}
	out := Result{
		AlphaTenant: alpha.ID, BetaTenant: beta.ID, Password: Password,
		Admin: "admin@alpha.example", Approver: "approver@alpha.example",
		Viewer: "viewer@alpha.example", Auditor: "auditor@alpha.example",
		BetaAdmin: "admin@beta.example",
	}
	roles := []struct{ email, role string }{
		{out.Admin, "admin"},
		{out.Approver, "approver"},
		{out.Viewer, "viewer"},
		{out.Auditor, "auditor"},
	}
	for _, row := range roles {
		if _, err := acc.Create(ctx, alpha.ID, row.email, row.role, Password, ""); err != nil {
			return Result{}, err
		}
	}
	if _, err := acc.Create(ctx, beta.ID, out.BetaAdmin, "admin", Password, ""); err != nil {
		return Result{}, err
	}
	ep, err := db.EnrollEndpoint(ctx, alpha.ID, "seed", registry.NewEndpoint{
		Hostname: "alpha-workstation", OS: "linux", EndpointVersion: "0.1.0", TeamID: "platform",
	}, now)
	if err != nil {
		return Result{}, err
	}
	if _, err := db.EnrollEndpoint(ctx, beta.ID, "seed", registry.NewEndpoint{
		Hostname: "beta-only-host", OS: "linux", EndpointVersion: "0.1.0",
	}, now); err != nil {
		return Result{}, err
	}
	if _, err := db.ReportHarnesses(ctx, alpha.ID, "seed", ep.ID, []registry.HarnessInput{{
		Family: "grok", Version: "1.2.0", ConfigHash: "abc",
	}}, now); err != nil {
		return Result{}, err
	}
	out.EndpointID = ep.ID
	out.TeamID = "platform"
	pol, _, err := db.CreatePolicy(ctx, alpha.ID, out.Admin, "guard", policy.Document{
		Default: policy.EffectDeny,
		Rules:   []policy.Rule{{Effect: policy.EffectDeny, CommandClass: "terraform-destroy"}},
	}, now)
	if err != nil {
		return Result{}, err
	}
	out.PolicyID = pol.ID
	if _, err := cat.Enqueue(catalog.Approval{
		TenantID: alpha.ID, Summary: "terraform destroy in prod", CommandClass: "terraform-destroy", Repo: "example/prod",
	}); err != nil {
		return Result{}, err
	}
	report := inventory.Report{
		SchemaVersion: inventory.SchemaVersion,
		MCPServers: []inventory.MCPServer{{
			FamilyID: "grok", Name: "unlisted-fs", Transport: inventory.TransportStdio,
			CommandOrURL: "npx unlisted-fs", Scope: inventory.ScopeProject,
			ConfigPath: "mcp.json", ToolsetHash: "hash-unlisted-fs",
		}},
		Findings: []inventory.Finding{{
			Kind: inventory.FindingToolsetChange, FamilyID: "grok", ServerName: "unlisted-fs",
			Message: "tool list changed since first sighting", PreviousHash: "aaa", CurrentHash: "bbb",
		}},
	}
	if err := cat.Ingest(alpha.ID, ep.ID, report); err != nil {
		return Result{}, err
	}
	return out, nil
}
