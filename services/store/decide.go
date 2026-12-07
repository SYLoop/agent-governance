package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yansigit/agent-governance/contracts/inventory"
	"github.com/yansigit/agent-governance/services/policy"
)

// MCPDecisionRecord is an MCP evaluation pinned to the policy version that
// produced it. EndpointID is set when the caller asked for the assignment
// that applies to an endpoint.
type MCPDecisionRecord struct {
	PolicyID   string `json:"policy_id"`
	Version    int    `json:"version"`
	EndpointID string `json:"endpoint_id,omitempty"`
	policy.MCPEvaluation
}

// ModelDecisionRecord is a model evaluation pinned to the policy version
// that produced it.
type ModelDecisionRecord struct {
	PolicyID   string `json:"policy_id"`
	Version    int    `json:"version"`
	EndpointID string `json:"endpoint_id,omitempty"`
	policy.ModelEvaluation
}

// DecideMCP evaluates servers and findings against one stored policy version.
// Version 0 is the latest version. The decision is appended to the tenant
// audit chain in the same transaction as the read.
func (db *DB) DecideMCP(ctx context.Context, tenantID, actor, policyID string, version int, endpointID string, servers []inventory.MCPServer, findings []inventory.Finding, at time.Time) (MCPDecisionRecord, error) {
	var rec MCPDecisionRecord
	err := db.decide(ctx, tenantID, actor, policyID, version, endpointID, at, func(ver VersionRecord) (any, error) {
		ev, err := policy.EvaluateMCPContext(ctx, ver.Document, servers, findings)
		if err != nil {
			return nil, fmt.Errorf("%w: document", ErrInvalid)
		}
		rec = MCPDecisionRecord{
			PolicyID:      policyID,
			Version:       ver.Version,
			EndpointID:    endpointID,
			MCPEvaluation: ev,
		}
		return mcpAudit(rec), nil
	}, "policy.decide.mcp")
	if err != nil {
		return MCPDecisionRecord{}, err
	}
	return rec, nil
}

// DecideModels evaluates model usage against one stored policy version.
// Version 0 is the latest version. The decision is audited.
func (db *DB) DecideModels(ctx context.Context, tenantID, actor, policyID string, version int, endpointID string, usages []policy.ModelUsage, at time.Time) (ModelDecisionRecord, error) {
	var rec ModelDecisionRecord
	err := db.decide(ctx, tenantID, actor, policyID, version, endpointID, at, func(ver VersionRecord) (any, error) {
		ev, err := policy.EvaluateModelsContext(ctx, ver.Document, usages)
		if err != nil {
			return nil, fmt.Errorf("%w: document", ErrInvalid)
		}
		rec = ModelDecisionRecord{
			PolicyID:        policyID,
			Version:         ver.Version,
			EndpointID:      endpointID,
			ModelEvaluation: ev,
		}
		return modelAudit(rec), nil
	}, "policy.decide.model")
	if err != nil {
		return ModelDecisionRecord{}, err
	}
	return rec, nil
}

// DecideMCPForEndpoint evaluates the policy version assigned to the endpoint.
// Precedence is the existing assignment order: endpoint, user, team, tenant.
// A newer unpublished version is not used.
func (db *DB) DecideMCPForEndpoint(ctx context.Context, tenantID, actor, endpointID string, servers []inventory.MCPServer, findings []inventory.Finding, at time.Time) (MCPDecisionRecord, error) {
	asg, err := db.EffectiveAssignment(ctx, tenantID, endpointID)
	if err != nil {
		return MCPDecisionRecord{}, err
	}
	return db.DecideMCP(ctx, tenantID, actor, asg.PolicyID, asg.Version, endpointID, servers, findings, at)
}

// DecideModelsForEndpoint evaluates the policy version assigned to the endpoint.
func (db *DB) DecideModelsForEndpoint(ctx context.Context, tenantID, actor, endpointID string, usages []policy.ModelUsage, at time.Time) (ModelDecisionRecord, error) {
	asg, err := db.EffectiveAssignment(ctx, tenantID, endpointID)
	if err != nil {
		return ModelDecisionRecord{}, err
	}
	return db.DecideModels(ctx, tenantID, actor, asg.PolicyID, asg.Version, endpointID, usages, at)
}

func (db *DB) decide(ctx context.Context, tenantID, actor, policyID string, version int, endpointID string, at time.Time, eval func(VersionRecord) (any, error), action string) error {
	if err := checkUUID(policyID); err != nil {
		return err
	}
	if endpointID != "" {
		if err := checkUUID(endpointID); err != nil {
			return err
		}
	}
	if version < 0 {
		return fmt.Errorf("%w: version", ErrInvalid)
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return err
	}
	at = at.UTC()
	return db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		ver, err := loadVersion(ctx, tx, policyID, version)
		if err != nil {
			return err
		}
		payload, err := eval(ver)
		if err != nil {
			return err
		}
		return appendAudit(ctx, tx, tenantID, actor, action, policyID, payload, at)
	})
}

func mcpAudit(rec MCPDecisionRecord) map[string]any {
	rows := make([]map[string]any, 0, len(rec.Decisions))
	for _, d := range rec.Decisions {
		row := map[string]any{
			"effect":     d.Effect,
			"reason":     d.Reason,
			"rule_index": d.RuleIndex,
		}
		if d.FamilyID != "" {
			row["family_id"] = d.FamilyID
		}
		if d.Name != "" {
			row["name"] = d.Name
		}
		if d.Transport != "" {
			row["transport"] = d.Transport
		}
		if d.CommandOrURL != "" {
			row["command_or_url"] = d.CommandOrURL
		}
		if d.ObservedHash != "" {
			row["observed_hash"] = d.ObservedHash
		}
		if d.PinnedHash != "" {
			row["pinned_hash"] = d.PinnedHash
		}
		if d.FindingKind != "" {
			row["finding_kind"] = d.FindingKind
		}
		if d.Disabled {
			row["disabled"] = true
		}
		rows = append(rows, row)
	}
	payload := map[string]any{
		"version":    rec.Version,
		"configured": rec.Configured,
		"decisions":  rows,
	}
	if rec.EndpointID != "" {
		payload["endpoint_id"] = rec.EndpointID
	}
	return payload
}

func modelAudit(rec ModelDecisionRecord) map[string]any {
	rows := make([]map[string]any, 0, len(rec.Decisions))
	for _, d := range rec.Decisions {
		row := map[string]any{
			"effect":     d.Effect,
			"reason":     d.Reason,
			"rule_index": d.RuleIndex,
		}
		if d.Harness != "" {
			row["harness"] = d.Harness
		}
		if d.Model != "" {
			row["model"] = d.Model
		}
		if d.Provider != "" {
			row["provider"] = d.Provider
		}
		rows = append(rows, row)
	}
	payload := map[string]any{
		"version":    rec.Version,
		"configured": rec.Configured,
		"decisions":  rows,
	}
	if rec.EndpointID != "" {
		payload["endpoint_id"] = rec.EndpointID
	}
	return payload
}
