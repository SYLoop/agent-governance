package policy

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/yansigit/agent-governance/contracts/inventory"
)

const (
	pinHash  = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	nextHash = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
)

func TestMCPAllowsPinnedServer(t *testing.T) {
	doc := allowlist(MCPAllowlist{
		UnknownMode: "deny",
		RugPullMode: "deny",
		Servers: []MCPServerRule{{
			Command:     "npx -y @scope/pkg",
			ToolsetHash: pinHash,
		}},
	})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		FamilyID: "claude-code", Name: "pkg", Transport: inventory.TransportStdio,
		CommandOrURL: "npx -y @scope/pkg", ToolsetHash: strings.ToUpper(pinHash),
	}}, nil)
	if !got.Configured || len(got.Decisions) != 1 {
		t.Fatalf("eval = %+v", got)
	}
	d := got.Decisions[0]
	if d.Effect != DecisionAllowed || d.Reason != ReasonAllow || d.RuleIndex != 0 {
		t.Fatalf("decision = %+v", d)
	}
	if d.ObservedHash != pinHash || d.PinnedHash != pinHash {
		t.Fatalf("hashes = %+v", d)
	}
}

func TestMCPDeniesUnknownAndFlagMode(t *testing.T) {
	deny := allowlist(MCPAllowlist{UnknownMode: "deny"})
	blocked := mustMCP(t, deny, []inventory.MCPServer{{
		Name: "other", Transport: inventory.TransportStdio, CommandOrURL: "uvx other",
	}}, nil)
	if blocked.Decisions[0].Effect != DecisionBlocked || blocked.Decisions[0].Reason != ReasonUnknown || blocked.Decisions[0].RuleIndex != -1 {
		t.Fatalf("deny = %+v", blocked.Decisions[0])
	}

	flag := allowlist(MCPAllowlist{UnknownMode: "flagged"})
	flagged := mustMCP(t, flag, []inventory.MCPServer{{
		Name: "other", Transport: inventory.TransportStdio, CommandOrURL: "uvx other",
	}}, nil)
	if flagged.Decisions[0].Effect != DecisionFlagged || flagged.Decisions[0].Reason != ReasonUnknown {
		t.Fatalf("flag = %+v", flagged.Decisions[0])
	}
}

func TestMCPEmptyAllowlistDeniesEveryServer(t *testing.T) {
	doc := allowlist(MCPAllowlist{})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "npx -y @scope/pkg",
	}}, nil)
	if got.Decisions[0].Effect != DecisionBlocked || got.Decisions[0].Reason != ReasonUnknown {
		t.Fatalf("decision = %+v", got.Decisions[0])
	}
}

func TestMCPAbsentSectionIsUnset(t *testing.T) {
	got := mustMCP(t, Document{Default: EffectAllow}, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "npx -y @scope/pkg",
	}}, nil)
	if got.Configured || got.Decisions[0].Effect != DecisionUnset || got.Decisions[0].Reason != ReasonNotConfigured {
		t.Fatalf("eval = %+v", got)
	}
	if got.Decisions[0].Effect == DecisionAllowed {
		t.Fatal("unset was treated as allow")
	}
}

func TestMCPHashDriftAndFinding(t *testing.T) {
	doc := allowlist(MCPAllowlist{
		RugPullMode: "deny",
		Servers: []MCPServerRule{{
			Command: "npx -y @scope/pkg", ToolsetHash: pinHash,
		}},
	})
	drift := mustMCP(t, doc, []inventory.MCPServer{{
		FamilyID: "grok", Name: "pkg", Transport: inventory.TransportStdio,
		CommandOrURL: "npx -y @scope/pkg", ToolsetHash: nextHash,
	}}, nil)
	if drift.Decisions[0].Effect != DecisionBlocked || drift.Decisions[0].Reason != ReasonRugPull {
		t.Fatalf("drift = %+v", drift.Decisions[0])
	}

	flagged := mustMCP(t, allowlist(MCPAllowlist{
		RugPullMode: "flag",
		Servers:     []MCPServerRule{{Command: "npx -y @scope/pkg", ToolsetHash: pinHash}},
	}), []inventory.MCPServer{{
		FamilyID: "grok", Name: "pkg", Transport: inventory.TransportStdio,
		CommandOrURL: "npx -y @scope/pkg",
	}}, []inventory.Finding{{
		Kind: inventory.FindingToolsetChange, FamilyID: "grok", ServerName: "pkg",
		Transport: inventory.TransportStdio, CommandOrURL: "npx -y @scope/pkg",
		PreviousHash: pinHash, CurrentHash: nextHash,
	}})
	if flagged.Decisions[0].Effect != DecisionFlagged || flagged.Decisions[0].Reason != ReasonRugPull {
		t.Fatalf("finding drift = %+v", flagged.Decisions[0])
	}
	if flagged.Decisions[0].ObservedHash != nextHash {
		t.Fatalf("observed = %+v", flagged.Decisions[0])
	}

	repinned := mustMCP(t, allowlist(MCPAllowlist{
		RugPullMode: "deny",
		Servers:     []MCPServerRule{{Command: "npx -y @scope/pkg", ToolsetHash: nextHash}},
	}), []inventory.MCPServer{{
		FamilyID: "grok", Name: "pkg", Transport: inventory.TransportStdio,
		CommandOrURL: "npx -y @scope/pkg", ToolsetHash: nextHash,
	}}, []inventory.Finding{{
		Kind: inventory.FindingToolsetChange, CommandOrURL: "npx -y @scope/pkg",
		PreviousHash: pinHash, CurrentHash: nextHash,
	}})
	if repinned.Decisions[0].Effect != DecisionAllowed || repinned.Decisions[0].Reason != ReasonAllow {
		t.Fatalf("repin = %+v", repinned.Decisions[0])
	}
	if repinned.Decisions[0].FindingKind != inventory.FindingToolsetChange {
		t.Fatalf("finding was dropped: %+v", repinned.Decisions[0])
	}
}

func TestMCPUnpinnedChangeIsRugPull(t *testing.T) {
	doc := allowlist(MCPAllowlist{
		RugPullMode: "block",
		Servers:     []MCPServerRule{{Package: "@scope/pkg"}},
	})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "npx -y @scope/pkg", ToolsetHash: nextHash,
	}}, []inventory.Finding{{
		Kind: inventory.FindingToolsetChange, CommandOrURL: "npx -y @scope/pkg",
		PreviousHash: pinHash, CurrentHash: nextHash,
	}})
	if got.Decisions[0].Effect != DecisionBlocked || got.Decisions[0].Reason != ReasonRugPull {
		t.Fatalf("decision = %+v", got.Decisions[0])
	}
}

func TestMCPUnobservedPinIsFlaggedNotBlocked(t *testing.T) {
	doc := allowlist(MCPAllowlist{
		RugPullMode: "deny",
		Servers:     []MCPServerRule{{Command: "uvx tool", ToolsetHash: pinHash}},
	})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "uvx tool",
	}}, nil)
	d := got.Decisions[0]
	if d.Effect != DecisionFlagged || d.Reason != ReasonHashUnobserved {
		t.Fatalf("decision = %+v", d)
	}
}

func TestMCPFindingForAnotherServerDoesNotDrift(t *testing.T) {
	doc := allowlist(MCPAllowlist{
		Servers: []MCPServerRule{{Command: "uvx tool", ToolsetHash: pinHash}},
	})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		Name: "tool", Transport: inventory.TransportStdio, CommandOrURL: "uvx tool", ToolsetHash: pinHash,
	}}, []inventory.Finding{{
		Kind: inventory.FindingToolsetChange, ServerName: "other", CommandOrURL: "uvx other",
		CurrentHash: nextHash,
	}})
	if got.Decisions[0].Effect != DecisionAllowed || got.Decisions[0].FindingKind != "" {
		t.Fatalf("decision = %+v", got.Decisions[0])
	}
}

func TestMCPUnknownIgnoresRugPullFinding(t *testing.T) {
	doc := allowlist(MCPAllowlist{UnknownMode: "flag"})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		Name: "new", Transport: inventory.TransportStdio, CommandOrURL: "uvx new",
	}}, []inventory.Finding{{
		Kind: inventory.FindingToolsetChange, ServerName: "new", CommandOrURL: "uvx new",
		CurrentHash: nextHash,
	}})
	d := got.Decisions[0]
	if d.Effect != DecisionFlagged || d.Reason != ReasonUnknown || d.FindingKind != inventory.FindingToolsetChange {
		t.Fatalf("decision = %+v", d)
	}
}

func TestMCPWildcardAndSpecificity(t *testing.T) {
	doc := allowlist(MCPAllowlist{
		UnknownMode: "deny",
		RugPullMode: "deny",
		Servers: []MCPServerRule{
			{Command: "**"},
			{Command: "npx -y @scope/pkg", ToolsetHash: pinHash},
		},
	})
	drift := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "npx -y @scope/pkg", ToolsetHash: nextHash,
	}}, nil)
	if drift.Decisions[0].RuleIndex != 1 || drift.Decisions[0].Reason != ReasonRugPull {
		t.Fatalf("specific = %+v", drift.Decisions[0])
	}

	star := allowlist(MCPAllowlist{Servers: []MCPServerRule{{Command: "*"}}})
	miss := mustMCP(t, star, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "npx -y @scope/pkg",
	}}, nil)
	if miss.Decisions[0].Reason != ReasonUnknown {
		t.Fatalf("* matched a slash: %+v", miss.Decisions[0])
	}

	any := allowlist(MCPAllowlist{Servers: []MCPServerRule{{Command: "**"}}})
	hit := mustMCP(t, any, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "npx -y @scope/pkg",
	}}, nil)
	if hit.Decisions[0].Effect != DecisionAllowed {
		t.Fatalf("** = %+v", hit.Decisions[0])
	}
}

func TestMCPURLGlobsAndSecretRedaction(t *testing.T) {
	doc := allowlist(MCPAllowlist{
		Servers: []MCPServerRule{{URL: "https://mcp.example.com/*"}},
	})
	one := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportHTTP, CommandOrURL: "https://mcp.example.com/v1",
	}}, nil)
	if one.Decisions[0].Effect != DecisionAllowed {
		t.Fatalf("one segment = %+v", one.Decisions[0])
	}
	two := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportHTTP, CommandOrURL: "https://mcp.example.com/v1/extra",
	}}, nil)
	if two.Decisions[0].Reason != ReasonUnknown {
		t.Fatalf("two segments = %+v", two.Decisions[0])
	}

	wide := allowlist(MCPAllowlist{Servers: []MCPServerRule{{URL: "https://*.example.com/**"}}})
	sub := mustMCP(t, wide, []inventory.MCPServer{{
		Transport:    inventory.TransportHTTP,
		CommandOrURL: "https://user:token@mcp.example.com/a/b?key=secret#frag",
	}}, nil)
	d := sub.Decisions[0]
	if d.Effect != DecisionAllowed || d.CommandOrURL != "https://mcp.example.com/a/b" {
		t.Fatalf("redacted = %+v", d)
	}
	if strings.Contains(d.CommandOrURL, "token") || strings.Contains(d.CommandOrURL, "secret") {
		t.Fatalf("secret leaked: %s", d.CommandOrURL)
	}
	other := mustMCP(t, wide, []inventory.MCPServer{{
		Transport: inventory.TransportHTTP, CommandOrURL: "https://evil.com/a",
	}}, nil)
	if other.Decisions[0].Reason != ReasonUnknown {
		t.Fatalf("evil = %+v", other.Decisions[0])
	}
}

func TestMCPPackageIdentity(t *testing.T) {
	doc := allowlist(MCPAllowlist{Servers: []MCPServerRule{{Package: "@scope/*"}}})
	cases := []struct {
		command string
		want    string
	}{
		{"npx -y @scope/pkg /tmp", DecisionAllowed},
		{`npx -y "@scope/name"`, DecisionAllowed},
		{"uvx mcp-server-git", DecisionBlocked},
		{"docker run -i --rm mcp/github", DecisionBlocked},
		{"python -m mcp_server", DecisionBlocked},
		{"/usr/local/bin/mcp-server --stdio", DecisionBlocked},
	}
	for _, tc := range cases {
		got := mustMCP(t, doc, []inventory.MCPServer{{
			Transport: inventory.TransportStdio, CommandOrURL: tc.command,
		}}, nil)
		if got.Decisions[0].Effect != tc.want {
			t.Fatalf("%s effect = %s, want %s", tc.command, got.Decisions[0].Effect, tc.want)
		}
	}
	pkg := allowlist(MCPAllowlist{Servers: []MCPServerRule{{Package: "mcp/github"}}})
	docker := mustMCP(t, pkg, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "docker run -i --rm mcp/github",
	}}, nil)
	if docker.Decisions[0].Effect != DecisionAllowed {
		t.Fatalf("docker = %+v", docker.Decisions[0])
	}
	if packageOf("python -m mcp_server") != "mcp_server" {
		t.Fatalf("python package = %s", packageOf("python -m mcp_server"))
	}
	if packageOf("/usr/local/bin/mcp-server --stdio") != "mcp-server" {
		t.Fatalf("binary package = %s", packageOf("/usr/local/bin/mcp-server --stdio"))
	}
	if packageOf("uv x mcp-server-git") != "mcp-server-git" {
		t.Fatalf("uv package = %s", packageOf("uv x mcp-server-git"))
	}
}

func TestMCPPackageDoesNotMatchURL(t *testing.T) {
	doc := allowlist(MCPAllowlist{Servers: []MCPServerRule{{Package: "mcp"}}})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportHTTP, CommandOrURL: "https://mcp.example.com/mcp",
	}}, nil)
	if got.Decisions[0].Reason != ReasonUnknown {
		t.Fatalf("url matched package: %+v", got.Decisions[0])
	}
}

func TestMCPEmptyIdentityDoesNotMatchWildcard(t *testing.T) {
	doc := allowlist(MCPAllowlist{Servers: []MCPServerRule{{Command: "**"}, {URL: "**"}}})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "",
	}}, nil)
	if got.Decisions[0].Reason != ReasonUnknown {
		t.Fatalf("empty matched: %+v", got.Decisions[0])
	}
}

func TestMCPEqualSpecificityPrefersMatchingPin(t *testing.T) {
	doc := allowlist(MCPAllowlist{Servers: []MCPServerRule{
		{Command: "uvx tool", ToolsetHash: pinHash},
		{Command: "uvx tool", ToolsetHash: nextHash},
	}})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "uvx tool", ToolsetHash: nextHash,
	}}, nil)
	if got.Decisions[0].RuleIndex != 1 || got.Decisions[0].Effect != DecisionAllowed {
		t.Fatalf("decision = %+v", got.Decisions[0])
	}
}

func TestMCPDisabledServerStillDecided(t *testing.T) {
	doc := allowlist(MCPAllowlist{Servers: []MCPServerRule{{Command: "uvx tool"}}})
	got := mustMCP(t, doc, []inventory.MCPServer{{
		Transport: inventory.TransportStdio, CommandOrURL: "uvx tool", Disabled: true,
	}}, nil)
	if !got.Decisions[0].Disabled || got.Decisions[0].Effect != DecisionAllowed {
		t.Fatalf("decision = %+v", got.Decisions[0])
	}
}

func TestMCPNameAndTransportConstraints(t *testing.T) {
	doc := allowlist(MCPAllowlist{Servers: []MCPServerRule{{
		Command: "uvx tool", Name: "files*", Transport: inventory.TransportStdio,
	}}})
	ok := mustMCP(t, doc, []inventory.MCPServer{{
		Name: "filesystem", Transport: inventory.TransportStdio, CommandOrURL: "uvx tool",
	}}, nil)
	if ok.Decisions[0].Effect != DecisionAllowed {
		t.Fatalf("name = %+v", ok.Decisions[0])
	}
	http := mustMCP(t, doc, []inventory.MCPServer{{
		Name: "filesystem", Transport: inventory.TransportHTTP, CommandOrURL: "uvx tool",
	}}, nil)
	if http.Decisions[0].Reason != ReasonUnknown {
		t.Fatalf("transport = %+v", http.Decisions[0])
	}
}

func TestMCPRejectsBadPolicy(t *testing.T) {
	cases := []MCPAllowlist{
		{UnknownMode: "permit"},
		{Servers: []MCPServerRule{{Name: "only"}}},
		{Servers: []MCPServerRule{{Command: "uvx tool", URL: "https://example.com"}}},
		{Servers: []MCPServerRule{{Command: "["}}},
		{Servers: []MCPServerRule{{URL: "https://user:token@example.com/mcp"}}},
		{Servers: []MCPServerRule{{URL: "https://example.com/mcp?token=1"}}},
		{Servers: []MCPServerRule{{Command: "uvx tool", ToolsetHash: "abcd"}}},
		{Servers: []MCPServerRule{{Command: "uvx tool", Transport: "sse"}}},
	}
	for _, list := range cases {
		if err := Validate(Document{Default: EffectDeny, MCP: &list}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("list %+v err = %v", list, err)
		}
		if _, err := EvaluateMCP(Document{MCP: &list}, nil, nil); !errors.Is(err, ErrInvalid) {
			t.Fatalf("evaluate list %+v err = %v", list, err)
		}
	}
}

func TestMCPDoesNotChangeToolCallDecision(t *testing.T) {
	doc := Document{
		Default: EffectAllow,
		Rules:   []Rule{{Effect: EffectDeny, CommandClass: "terraform-destroy"}},
		MCP:     &MCPAllowlist{UnknownMode: "deny"},
	}
	got, err := Evaluate(doc, Action{CommandClass: "terraform-destroy"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Effect != EffectDeny || got.RuleIndex != 0 {
		t.Fatalf("decision = %+v", got)
	}
}

func TestMCPDocumentRoundTrip(t *testing.T) {
	doc := Document{
		Default:     EffectDeny,
		BudgetRules: []byte(`{"cap_usd":"10"}`),
		MCP: &MCPAllowlist{
			UnknownMode: "flag",
			RugPullMode: "deny",
			Servers:     []MCPServerRule{{Package: "@scope/*", ToolsetHash: pinHash}},
		},
		Models: &ModelPolicy{
			Default: EffectDeny,
			Rules:   []ModelRule{{Harness: "claude-code", Model: "claude-*", Effect: EffectAllow}},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	var back Document
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if back.MCP == nil || back.MCP.UnknownMode != "flag" || back.Models == nil || back.Models.Rules[0].Harness != "claude-code" {
		t.Fatalf("round trip = %+v", back)
	}
	if !bytes.Contains(back.BudgetRules, []byte("cap_usd")) {
		t.Fatalf("budget = %s", back.BudgetRules)
	}
	if bytes.Contains(raw, []byte(`"mcp":null`)) || bytes.Contains(raw, []byte(`"models":null`)) {
		t.Fatalf("document = %s", raw)
	}
}

func TestPackageExtraction(t *testing.T) {
	if packageOf(`npx -y "@scope/pkg with space"`) != "@scope/pkg with space" {
		t.Fatalf("quoted = %q", packageOf(`npx -y "@scope/pkg with space"`))
	}
	if packageOf("npm exec --yes @scope/pkg") != "@scope/pkg" {
		t.Fatalf("npm = %q", packageOf("npm exec --yes @scope/pkg"))
	}
}

func allowlist(list MCPAllowlist) Document {
	return Document{Default: EffectDeny, MCP: &list}
}

func mustMCP(t *testing.T, doc Document, servers []inventory.MCPServer, findings []inventory.Finding) MCPEvaluation {
	t.Helper()
	got, err := EvaluateMCP(doc, servers, findings)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Decisions) != len(servers) {
		t.Fatalf("decisions = %d, servers = %d", len(got.Decisions), len(servers))
	}
	return got
}
