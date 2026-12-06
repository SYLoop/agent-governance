//go:build integration

package store_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/inventory"
	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/policy"
	"github.com/yansigit/agent-governance/services/store"
)

func TestDecisionsAreVersionedAuditedAndIsolated(t *testing.T) {
	reset(t)
	ctx := context.Background()
	at := time.Unix(1_700_000_300, 0).UTC()
	alpha, err := db.CreateTenant(ctx, "ada", "Alpha", "oss", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	beta, err := db.CreateTenant(ctx, "bea", "Beta", "oss", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	ep, err := db.EnrollEndpoint(ctx, alpha.ID, "ada", registry.NewEndpoint{
		Hostname: "box", OS: "linux", EndpointVersion: "0.1.0", TeamID: "platform",
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.EnrollEndpoint(ctx, alpha.ID, "ada", registry.NewEndpoint{
		Hostname: "other", OS: "linux", EndpointVersion: "0.1.0", TeamID: "research",
	}, at)
	if err != nil {
		t.Fatal(err)
	}

	v1 := policy.Document{
		Default: policy.EffectDeny,
		MCP: &policy.MCPAllowlist{
			UnknownMode: "flag",
			RugPullMode: "deny",
			Servers: []policy.MCPServerRule{{
				Command: "uvx tool", ToolsetHash: pinHash,
			}},
		},
		Models: &policy.ModelPolicy{
			Default: policy.EffectDeny,
			Rules:   []policy.ModelRule{{Harness: "claude-code", Model: "claude-*", Effect: policy.EffectAllow}},
		},
	}
	rec, _, err := db.CreatePolicy(ctx, alpha.ID, "ada", "guard", v1, at)
	if err != nil {
		t.Fatal(err)
	}
	v2 := v1
	v2.MCP = &policy.MCPAllowlist{UnknownMode: "deny", RugPullMode: "deny", Servers: v1.MCP.Servers}
	if _, err := db.AddPolicyVersion(ctx, alpha.ID, "ada", rec.ID, v2, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	servers := []inventory.MCPServer{{
		Name: "tool", Transport: inventory.TransportStdio, CommandOrURL: "uvx tool", ToolsetHash: pinHash,
	}}
	unknown := []inventory.MCPServer{{
		Name: "shadow", Transport: inventory.TransportStdio, CommandOrURL: "uvx shadow",
	}}
	allowed, err := db.DecideMCP(ctx, alpha.ID, "ada", rec.ID, 1, "", servers, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if allowed.Version != 1 || !allowed.Configured || allowed.Decisions[0].Effect != policy.DecisionAllowed {
		t.Fatalf("allow = %+v", allowed)
	}
	flagged, err := db.DecideMCP(ctx, alpha.ID, "ada", rec.ID, 1, "", unknown, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if flagged.Decisions[0].Effect != policy.DecisionFlagged || flagged.Decisions[0].Reason != policy.ReasonUnknown {
		t.Fatalf("v1 unknown = %+v", flagged.Decisions[0])
	}
	blocked, err := db.DecideMCP(ctx, alpha.ID, "ada", rec.ID, 2, "", unknown, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Version != 2 || blocked.Decisions[0].Effect != policy.DecisionBlocked {
		t.Fatalf("v2 unknown = %+v", blocked)
	}
	drift, err := db.DecideMCP(ctx, alpha.ID, "ada", rec.ID, 2, "", []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "uvx tool", ToolsetHash: nextHash,
	}}, []inventory.Finding{{
		Kind: inventory.FindingToolsetChange, CommandOrURL: "uvx tool",
		PreviousHash: pinHash, CurrentHash: nextHash,
	}}, at)
	if err != nil {
		t.Fatal(err)
	}
	if drift.Decisions[0].Effect != policy.DecisionBlocked || drift.Decisions[0].Reason != policy.ReasonRugPull {
		t.Fatalf("drift = %+v", drift.Decisions[0])
	}

	model, err := db.DecideModels(ctx, alpha.ID, "ada", rec.ID, 1, "", []policy.ModelUsage{
		{Harness: "cursor", Model: "claude-sonnet-4"},
		{Harness: "grok", Model: "gpt-5"},
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	if model.Decisions[0].Effect != string(policy.EffectDeny) || model.Decisions[0].Reason != policy.ReasonDefault {
		t.Fatalf("cursor claude = %+v", model.Decisions[0])
	}
	if model.Decisions[1].Effect != string(policy.EffectDeny) {
		t.Fatalf("gpt = %+v", model.Decisions[1])
	}
	claude, err := db.DecideModels(ctx, alpha.ID, "ada", rec.ID, 1, "", []policy.ModelUsage{
		{Harness: "claude-code", Model: "claude-opus"},
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	if claude.Decisions[0].Effect != string(policy.EffectAllow) || claude.Decisions[0].Provider != "anthropic" {
		t.Fatalf("claude = %+v", claude.Decisions[0])
	}

	if _, err := db.Assign(ctx, alpha.ID, "ada", rec.ID, 2, "tenant", alpha.ID, at); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Assign(ctx, alpha.ID, "ada", rec.ID, 1, "team", "platform", at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	team, err := db.DecideMCPForEndpoint(ctx, alpha.ID, "ada", ep.ID, unknown, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if team.Version != 1 || team.EndpointID != ep.ID || team.Decisions[0].Effect != policy.DecisionFlagged {
		t.Fatalf("team = %+v", team)
	}
	tenantDecision, err := db.DecideMCPForEndpoint(ctx, alpha.ID, "ada", other.ID, unknown, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if tenantDecision.Version != 2 || tenantDecision.Decisions[0].Effect != policy.DecisionBlocked {
		t.Fatalf("tenant = %+v", tenantDecision)
	}
	teamModel, err := db.DecideModelsForEndpoint(ctx, alpha.ID, "ada", ep.ID, []policy.ModelUsage{
		{Harness: "claude-code", Model: "claude-opus"},
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	if teamModel.Version != 1 || teamModel.Decisions[0].Effect != string(policy.EffectAllow) {
		t.Fatalf("team model = %+v", teamModel)
	}

	if _, err := db.DecideMCP(ctx, beta.ID, "bea", rec.ID, 1, "", servers, nil, at); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-tenant decide err = %v", err)
	}
	if _, err := db.DecideMCPForEndpoint(ctx, beta.ID, "bea", ep.ID, servers, nil, at); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-tenant endpoint err = %v", err)
	}
	betaEntries, err := db.ListAudit(ctx, beta.ID, store.AuditFilter{Action: "policy.decide.mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if len(betaEntries) != 0 {
		t.Fatalf("beta saw %d decisions", len(betaEntries))
	}
	entries, err := db.ListAudit(ctx, alpha.ID, store.AuditFilter{Action: "policy.decide.mcp"})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) < 4 {
		t.Fatalf("audit entries = %d", len(entries))
	}
	var sawEndpoint bool
	for _, entry := range entries {
		if entry.Actor != "ada" || entry.Target != rec.ID {
			t.Fatalf("entry = %+v", entry)
		}
		if strings.Contains(string(entry.Payload), ep.ID) {
			sawEndpoint = true
		}
		if strings.Contains(string(entry.Payload), "token") || strings.Contains(string(entry.Payload), "secret") {
			t.Fatalf("audit payload leaked: %s", entry.Payload)
		}
	}
	if !sawEndpoint {
		t.Fatal("endpoint decision was not audited")
	}
	if err := db.VerifyAudit(ctx, alpha.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.VerifyAudit(ctx, beta.ID); err != nil {
		t.Fatal(err)
	}

	secret, err := db.DecideMCP(ctx, alpha.ID, "ada", rec.ID, 1, "", []inventory.MCPServer{{
		Transport:    inventory.TransportHTTP,
		CommandOrURL: "https://user:token@mcp.example.com/mcp?key=secret",
	}}, nil, at)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(secret.Decisions[0].CommandOrURL, "token") || strings.Contains(secret.Decisions[0].CommandOrURL, "secret") {
		t.Fatalf("response leaked %s", secret.Decisions[0].CommandOrURL)
	}
	raw, err := json.Marshal(secret)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "token") {
		t.Fatalf("json leaked %s", raw)
	}
}

const (
	pinHash  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	nextHash = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)
