//go:build integration

package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/yansigit/agent-governance/services/policy"
	"github.com/yansigit/agent-governance/services/policy/metrics"
	"github.com/yansigit/agent-governance/services/store"
)

func TestHTTPDecisionsAllowDenyDriftAndIsolation(t *testing.T) {
	reset(t)
	c := newClient(t, metrics.New())
	var tenant struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(c.must(http.MethodPost, "/v1/tenants", map[string]any{"name": "Alpha", "plan": "oss"}), &tenant); err != nil {
		t.Fatal(err)
	}
	c.tenant = tenant.ID
	var other struct {
		ID string `json:"id"`
	}
	status, body, _ := c.do(http.MethodPost, "/v1/tenants", map[string]any{"name": "Beta", "plan": "oss"}, "")
	if status != http.StatusCreated {
		t.Fatalf("beta %d %s", status, body)
	}
	if err := json.Unmarshal(body, &other); err != nil {
		t.Fatal(err)
	}

	var created struct {
		Policy struct {
			ID string `json:"id"`
		} `json:"policy"`
	}
	raw := c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/policies", map[string]any{
		"name":    "mcp",
		"default": "deny",
		"mcp": map[string]any{
			"unknown_mode":  "deny",
			"rug_pull_mode": "flag",
			"servers": []map[string]string{{
				"package":      "@scope/*",
				"toolset_hash": pinHash,
			}},
		},
		"models": map[string]any{
			"default": "deny",
			"rules": []map[string]string{{
				"harness": "grok",
				"model":   "grok-*",
				"effect":  "allow",
			}},
		},
	})
	if err := json.Unmarshal(raw, &created); err != nil {
		t.Fatal(err)
	}
	policyID := created.Policy.ID

	var mcp struct {
		Version    int  `json:"version"`
		Configured bool `json:"configured"`
		Decisions  []struct {
			Effect       string `json:"effect"`
			Reason       string `json:"reason"`
			CommandOrURL string `json:"command_or_url"`
		} `json:"decisions"`
	}
	raw = c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/policies/"+policyID+"/decisions/mcp", map[string]any{
		"version": 1,
		"servers": []map[string]any{
			{"name": "pkg", "transport": "stdio", "command_or_url": "npx -y @scope/pkg", "toolset_hash": pinHash},
			{"name": "shadow", "transport": "stdio", "command_or_url": "uvx shadow"},
			{"name": "pkg", "transport": "stdio", "command_or_url": "npx -y @scope/pkg", "toolset_hash": nextHash},
			{"transport": "http", "command_or_url": "https://user:token@mcp.example.com/mcp?key=secret"},
		},
		"findings": []map[string]string{{
			"kind": "toolset_change", "command_or_url": "npx -y @scope/pkg",
			"previous_hash": pinHash, "current_hash": nextHash,
		}},
	})
	if err := json.Unmarshal(raw, &mcp); err != nil {
		t.Fatal(err)
	}
	if mcp.Version != 1 || !mcp.Configured || len(mcp.Decisions) != 4 {
		t.Fatalf("mcp = %+v", mcp)
	}
	if mcp.Decisions[0].Effect != policy.DecisionAllowed || mcp.Decisions[0].Reason != policy.ReasonAllow {
		t.Fatalf("allow = %+v", mcp.Decisions[0])
	}
	if mcp.Decisions[1].Effect != policy.DecisionBlocked || mcp.Decisions[1].Reason != policy.ReasonUnknown {
		t.Fatalf("unknown = %+v", mcp.Decisions[1])
	}
	if mcp.Decisions[2].Effect != policy.DecisionFlagged || mcp.Decisions[2].Reason != policy.ReasonRugPull {
		t.Fatalf("drift = %+v", mcp.Decisions[2])
	}
	if strings.Contains(mcp.Decisions[3].CommandOrURL, "token") || strings.Contains(mcp.Decisions[3].CommandOrURL, "secret") {
		t.Fatalf("leaked %s", mcp.Decisions[3].CommandOrURL)
	}
	if mcp.Decisions[3].Reason != policy.ReasonUnknown {
		t.Fatalf("url = %+v", mcp.Decisions[3])
	}

	var models struct {
		Configured bool `json:"configured"`
		Decisions  []struct {
			Effect   string `json:"effect"`
			Reason   string `json:"reason"`
			Provider string `json:"provider"`
		} `json:"decisions"`
	}
	raw = c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/policies/"+policyID+"/decisions/models", map[string]any{
		"version": 0,
		"usages": []map[string]string{
			{"harness": "cursor", "model": "grok-4"},
			{"harness": "claude-code", "model": "claude-sonnet-4"},
		},
	})
	if err := json.Unmarshal(raw, &models); err != nil {
		t.Fatal(err)
	}
	if !models.Configured || models.Decisions[0].Effect != "allow" || models.Decisions[0].Provider != "xai" {
		t.Fatalf("grok = %+v", models.Decisions[0])
	}
	if models.Decisions[1].Effect != "deny" || models.Decisions[1].Reason != policy.ReasonDefault {
		t.Fatalf("claude = %+v", models.Decisions[1])
	}

	var ep struct {
		ID string `json:"id"`
	}
	raw = c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints", map[string]any{
		"hostname": "box", "os": "linux", "endpoint_version": "0.1.0", "team_id": "platform",
	})
	if err := json.Unmarshal(raw, &ep); err != nil {
		t.Fatal(err)
	}
	c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/assignments", map[string]any{
		"policy_id": policyID, "version": 1, "scope": "team", "scope_id": "platform",
	})
	raw = c.must(http.MethodPost, "/v1/tenants/"+c.tenant+"/endpoints/"+ep.ID+"/decisions/mcp", map[string]any{
		"servers": []map[string]string{{"transport": "stdio", "command_or_url": "uvx shadow"}},
	})
	var endpointDecision struct {
		Version    int    `json:"version"`
		EndpointID string `json:"endpoint_id"`
		Decisions  []struct {
			Effect string `json:"effect"`
		} `json:"decisions"`
	}
	if err := json.Unmarshal(raw, &endpointDecision); err != nil {
		t.Fatal(err)
	}
	if endpointDecision.Version != 1 || endpointDecision.EndpointID != ep.ID || endpointDecision.Decisions[0].Effect != policy.DecisionBlocked {
		t.Fatalf("endpoint = %+v", endpointDecision)
	}

	status, body, _ = c.do(http.MethodPost, "/v1/tenants/"+other.ID+"/policies/"+policyID+"/decisions/mcp", map[string]any{
		"servers": []map[string]string{{"transport": "stdio", "command_or_url": "uvx shadow"}},
	}, other.ID)
	if status != http.StatusNotFound {
		t.Fatalf("cross-tenant status=%d body=%s", status, body)
	}
	status, _, _ = c.do(http.MethodPost, "/v1/tenants/"+other.ID+"/policies/"+policyID+"/decisions/mcp", map[string]any{
		"servers": []map[string]string{},
	}, c.tenant)
	if status != http.StatusForbidden {
		t.Fatalf("mismatched header status=%d", status)
	}

	entries, err := db.ListAudit(c.t.Context(), c.tenant, store.AuditFilter{Action: "policy.decide.mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 2 {
		t.Fatalf("audited %d mcp decisions", len(entries))
	}
	for _, entry := range entries {
		if strings.Contains(string(entry.Payload), "token") || strings.Contains(string(entry.Payload), "secret") {
			t.Fatalf("audit leaked %s", entry.Payload)
		}
	}
	beta, err := db.ListAudit(c.t.Context(), other.ID, store.AuditFilter{Action: "policy.decide.mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if len(beta) != 0 {
		t.Fatalf("beta audit = %d", len(beta))
	}
}

const (
	pinHash  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	nextHash = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)
