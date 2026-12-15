package local

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	contract "github.com/SYProds/agent-governance/contracts/inventory"
	"github.com/SYProds/agent-governance/endpoint/agent/enforce"
	"github.com/SYProds/agent-governance/services/policy"
)

// MCPTool splits a harness tool name into MCP server and tool. Claude Code
// (and Codex) name MCP tools mcp__<server>__<tool>. OpenCode names them
// <sanitized server>_<tool>, so the configured server names are needed to
// split it.
func MCPTool(harness, tool string, opencodeServers []string) (server, name string, ok bool) {
	if strings.HasPrefix(tool, "mcp__") {
		rest := strings.TrimPrefix(tool, "mcp__")
		i := strings.Index(rest, "__")
		if i <= 0 {
			return "", "", false
		}
		return rest[:i], rest[i+2:], true
	}
	if harness == "opencode" {
		best := ""
		for _, s := range opencodeServers {
			p := sanitizeOpenCode(s) + "_"
			if strings.HasPrefix(tool, p) && len(p) > len(best) {
				best, server = p, s
			}
		}
		if best != "" {
			return server, strings.TrimPrefix(tool, best), true
		}
	}
	return "", "", false
}

var opencodeUnsafe = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

// sanitizeOpenCode matches OpenCode 1.19's tool-name sanitiser.
func sanitizeOpenCode(s string) string { return opencodeUnsafe.ReplaceAllString(s, "_") }

// MCPCheck applies the policy's MCP allowlist to an MCP tool call. The
// server's identity comes from the harness config (inventory scan). A tool
// name never seen on that server before is recorded as a toolset change:
// agov sees tool names in hook payloads, not the server's full tool list.
type MCPCheck struct {
	Policy    enforce.PolicySource
	Inventory func() (contract.Report, error)
	Seen      *ToolNames
	Ledger    *Ledger
	Harness   string
	Now       func() time.Time
}

func (c *MCPCheck) Name() string { return "mcp" }

func (c *MCPCheck) Check(ctx context.Context, p enforce.Proposal) (policy.Effect, string, error) {
	snap, err := c.Policy.Load()
	if err != nil {
		return "", "", err
	}
	if snap.Document.MCP == nil {
		return "", "", nil
	}
	if !strings.HasPrefix(p.Tool, "mcp__") && c.Harness != "opencode" {
		return "", "", nil
	}
	report, err := c.Inventory()
	if err != nil {
		return "", "", err
	}
	var names []string
	for _, s := range report.MCPServers {
		if s.FamilyID == c.Harness {
			names = append(names, s.Name)
		}
	}
	serverName, toolName, ok := MCPTool(c.Harness, p.Tool, names)
	if !ok {
		return "", "", nil
	}
	server := contract.MCPServer{FamilyID: c.Harness, Name: serverName, Transport: "unknown", CommandOrURL: "unknown:" + serverName}
	for _, s := range report.MCPServers {
		if s.FamilyID == c.Harness && s.Name == serverName && !s.Disabled {
			server = s
			break
		}
	}
	var findings []contract.Finding
	if c.Seen != nil {
		hash, changed, prev, err := c.Seen.Observe(server, toolName, c.now())
		if err != nil {
			return "", "", err
		}
		server.ToolsetHash = hash
		if changed {
			f := contract.Finding{
				Kind: "toolset_change", FamilyID: server.FamilyID, ServerName: server.Name,
				Transport: server.Transport, CommandOrURL: server.CommandOrURL,
				Message:      fmt.Sprintf("new tool %q on MCP server %q", toolName, server.Name),
				PreviousHash: prev, CurrentHash: hash, ObservedAt: c.now().Format(time.RFC3339),
			}
			findings = append(findings, f)
			c.record(ctx, "inventory.toolset_change", server.Name, f)
		}
	}
	eval, err := policy.EvaluateMCPContext(ctx, snap.Document, []contract.MCPServer{server}, findings)
	if err != nil {
		return "", "", err
	}
	if len(eval.Decisions) == 0 {
		return "", "", nil
	}
	d := eval.Decisions[0]
	switch d.Effect {
	case policy.DecisionBlocked:
		return policy.EffectDeny, fmt.Sprintf("MCP server %q blocked by policy (%s)", server.Name, d.Reason), nil
	case policy.DecisionFlagged:
		c.record(ctx, "mcp.flagged", server.Name, d)
	}
	return "", "", nil
}

func (c *MCPCheck) record(ctx context.Context, action, target string, body any) {
	if c.Ledger == nil {
		return
	}
	raw, _ := json.Marshal(body)
	_ = c.Ledger.Append(ctx, TenantID, "agov-hook", action, target, raw, c.now())
}

func (c *MCPCheck) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// ModelCheck applies the policy's model rules. The model comes from the hook
// payload or from what the session reported at start. When the harness
// reports no model, nothing is decided (and the ledger shows no model).
type ModelCheck struct {
	Policy   enforce.PolicySource
	Sessions SessionStore
	Harness  string
}

func (c *ModelCheck) Name() string { return "model" }

func (c *ModelCheck) Check(ctx context.Context, p enforce.Proposal) (policy.Effect, string, error) {
	snap, err := c.Policy.Load()
	if err != nil {
		return "", "", err
	}
	if snap.Document.Models == nil {
		return "", "", nil
	}
	model := p.Model
	if model == "" && p.SessionID != "" {
		if s, ok, _ := c.Sessions.Get(p.SessionID); ok {
			model = s.Model
		}
	}
	if model == "" {
		return "", "", nil
	}
	eval, err := policy.EvaluateModelsContext(ctx, snap.Document, []policy.ModelUsage{{Harness: c.Harness, Model: model}})
	if err != nil {
		return "", "", err
	}
	if len(eval.Decisions) > 0 && eval.Decisions[0].Effect == string(policy.EffectDeny) {
		return policy.EffectDeny, fmt.Sprintf("model %q is not allowed by policy", model), nil
	}
	return "", "", nil
}

// destructiveSQL matches DROP TABLE/DATABASE/SCHEMA and TRUNCATE.
var destructiveSQL = regexp.MustCompile(`(?is)\b(drop\s+(table|database|schema)|truncate\s+(table\s+)?[a-z_"\x60\[])`)

// SQLCheck looks for destructive SQL in a tool's structured input (a database
// MCP server's query argument, for example), which the shell classifier does
// not see. The policy decides the effect through the production-db class.
type SQLCheck struct {
	Policy enforce.PolicySource
	Raw    []byte
}

func (c *SQLCheck) Name() string { return "sql" }

func (c *SQLCheck) Check(ctx context.Context, p enforce.Proposal) (policy.Effect, string, error) {
	var payload struct {
		ToolInput map[string]any `json:"tool_input"`
	}
	if json.Unmarshal(c.Raw, &payload) != nil || payload.ToolInput == nil {
		return "", "", nil
	}
	hit := false
	for _, key := range []string{"query", "sql", "statement", "statements"} {
		if v, ok := payload.ToolInput[key].(string); ok && destructiveSQL.MatchString(v) {
			hit = true
		}
	}
	if !hit {
		return "", "", nil
	}
	snap, err := c.Policy.Load()
	if err != nil {
		return "", "", err
	}
	d, err := policy.EvaluateContext(ctx, snap.Document, policy.Action{CommandClass: enforce.ClassProductionDB, Tool: p.Tool, Harness: p.Family})
	if err != nil {
		return "", "", err
	}
	switch d.Effect {
	case policy.EffectDeny, policy.EffectHold:
		return d.Effect, fmt.Sprintf("destructive SQL in %s input (production-db by policy %s version %d)", p.Tool, snap.PolicyID, snap.Version), nil
	}
	return "", "", nil
}
