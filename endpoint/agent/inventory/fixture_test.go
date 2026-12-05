package inventory_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/harness"
	"github.com/yansigit/agent-governance/contracts/inventory"
	endpoint "github.com/yansigit/agent-governance/endpoint/agent/inventory"
)

func chmodBins(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if err := os.Chmod(filepath.Join(dir, entry.Name()), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func testdataPath(t *testing.T, elems ...string) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("caller")
	}
	parts := append([]string{filepath.Dir(file), "testdata"}, elems...)
	abs, err := filepath.Abs(filepath.Join(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

type wantServer struct {
	family    string
	scope     string
	name      string
	transport string
	command   string
	config    string
	project   string
	disabled  bool
}

func TestFixtureFleet(t *testing.T) {
	home := testdataPath(t, "fleet", "home")
	project := testdataPath(t, "fleet", "project")
	bin := testdataPath(t, "fleet", "bindir")
	chmodBins(t, bin)
	report, err := endpoint.Collect(endpoint.Options{
		HomeDir:     home,
		ProjectDirs: []string{project},
		BinDirs:     []string{bin},
	}, nil, nil, time.Date(2026, 12, 5, 22, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{
		"fixture-env-secret",
		"/var/data/app.db",
		"FIGMA_OAUTH_TOKEN",
		"PLAYWRIGHT_TOKEN",
		"SQLITE_DB_PATH",
		"CONTEXT7_API_KEY",
		"CURSOR_TOKEN",
		"should-not-count",
		"gemini-legacy",
	} {
		if strings.Contains(string(raw), forbidden) {
			t.Errorf("report contains %q", forbidden)
		}
	}
	if len(report.Findings) != 0 {
		t.Fatalf("fleet findings = %#v", report.Findings)
	}
	if report.SchemaVersion != inventory.SchemaVersion {
		t.Fatalf("schema = %d", report.SchemaVersion)
	}

	var ids []string
	byID := map[string]inventory.Installation{}
	for _, inst := range report.Installations {
		ids = append(ids, inst.FamilyID)
		byID[inst.FamilyID] = inst
		if inst.FamilyID == "cursor" || inst.FamilyID == "gemini" || inst.FamilyID == "gemini-cli" {
			t.Fatalf("unexpected family %s", inst.FamilyID)
		}
		for _, ev := range inst.Evidence {
			base := filepath.Base(ev.Path)
			if base == "gemini" || base == "agent" {
				t.Fatalf("unexpected evidence %s", ev.Path)
			}
		}
	}
	if !slices.Equal(ids, []string{"claude-code", "opencode", "codex", "grok", "agy"}) {
		t.Fatalf("families = %v", ids)
	}
	for _, id := range ids {
		family, ok := harness.Lookup(id)
		if !ok {
			t.Fatalf("family %s not in the contract", id)
		}
		if byID[id].DisplayName != family.DisplayName {
			t.Fatalf("display %s = %q", id, byID[id].DisplayName)
		}
	}
	grok := byID["grok"]
	if !slices.Equal(grok.Generations, []string{inventory.GenerationCursor, inventory.GenerationGrok}) {
		t.Fatalf("grok generations = %v", grok.Generations)
	}
	var sawCursor, sawGrok bool
	for _, ev := range grok.Evidence {
		if ev.Generation == inventory.GenerationCursor {
			sawCursor = true
		}
		if ev.Generation == inventory.GenerationGrok {
			sawGrok = true
		}
	}
	if !sawCursor || !sawGrok {
		t.Fatalf("grok evidence = %#v", grok.Evidence)
	}

	want := []wantServer{
		{family: "claude-code", scope: inventory.ScopeGlobal, name: "docs", transport: inventory.TransportHTTP, command: "https://code.claude.com/docs/mcp", config: "/home/.claude.json"},
		{family: "claude-code", scope: inventory.ScopeGlobal, name: "playwright", transport: inventory.TransportStdio, command: "npx -y @playwright/mcp@latest", config: "/home/.claude.json"},
		{family: "claude-code", scope: inventory.ScopeProject, name: "stripe", transport: inventory.TransportHTTP, command: "https://mcp.stripe.com", config: "/home/.claude.json", project: "/work/billing"},
		{family: "claude-code", scope: inventory.ScopeProject, name: "filesystem", transport: inventory.TransportStdio, command: "npx -y @modelcontextprotocol/server-filesystem /work/app", config: "/project/.mcp.json", project: project},
		{family: "claude-code", scope: inventory.ScopeProject, name: "shared-server", transport: inventory.TransportHTTP, command: "https://example.com/mcp", config: "/project/.mcp.json", project: project},
		{family: "opencode", scope: inventory.ScopeGlobal, name: "context7", transport: inventory.TransportHTTP, command: "https://mcp.context7.com/mcp", config: "/opencode.jsonc"},
		{family: "opencode", scope: inventory.ScopeGlobal, name: "playwright", transport: inventory.TransportStdio, command: "bunx @playwright/mcp", config: "/opencode.jsonc", disabled: true},
		{family: "opencode", scope: inventory.ScopeProject, name: "legacy-tools", transport: inventory.TransportHTTP, command: "https://legacy.example/mcp", config: "/.opencode/opencode.json", project: project},
		{family: "opencode", scope: inventory.ScopeProject, name: "repo-tools", transport: inventory.TransportStdio, command: "npx -y repo-mcp", config: "/project/opencode.json", project: project, disabled: true},
		{family: "codex", scope: inventory.ScopeGlobal, name: "context7", transport: inventory.TransportStdio, command: "npx -y @upstash/context7-mcp", config: "/home/.codex/config.toml"},
		{family: "codex", scope: inventory.ScopeGlobal, name: "docs", transport: inventory.TransportStdio, command: "docs-server --port 4000", config: "/home/.codex/config.toml", disabled: true},
		{family: "codex", scope: inventory.ScopeGlobal, name: "figma", transport: inventory.TransportHTTP, command: "https://mcp.figma.com/mcp", config: "/home/.codex/config.toml"},
		{family: "codex", scope: inventory.ScopeProject, name: "repo", transport: inventory.TransportStdio, command: "python -m repo_mcp", config: "/project/.codex/config.toml", project: project},
		{family: "grok", scope: inventory.ScopeGlobal, name: "cursor-fs", transport: inventory.TransportStdio, command: "npx -y @modelcontextprotocol/server-filesystem /home/dev", config: "/home/.cursor/mcp.json"},
		{family: "grok", scope: inventory.ScopeGlobal, name: "filesystem", transport: inventory.TransportStdio, command: "npx -y @modelcontextprotocol/server-filesystem /home/dev", config: "/home/.grok/config.toml"},
		{family: "grok", scope: inventory.ScopeGlobal, name: "linear", transport: inventory.TransportHTTP, command: "https://mcp.linear.app/mcp", config: "/home/.grok/config.toml", disabled: true},
		{family: "grok", scope: inventory.ScopeProject, name: "project-cursor", transport: inventory.TransportHTTP, command: "https://mcp.example.com/sse", config: "/project/.cursor/mcp.json", project: project},
		{family: "grok", scope: inventory.ScopeProject, name: "filesystem", transport: inventory.TransportStdio, command: "npx -y @modelcontextprotocol/server-filesystem /work/app", config: "/project/.grok/config.toml", project: project},
		{family: "agy", scope: inventory.ScopeGlobal, name: "remote-api", transport: inventory.TransportHTTP, command: "https://api.example.com/mcp/", config: "/mcp_config.json", disabled: true},
		{family: "agy", scope: inventory.ScopeGlobal, name: "sqlite-explorer", transport: inventory.TransportStdio, command: "node /usr/local/bin/sqlite-mcp-server.js", config: "/mcp_config.json"},
		{family: "agy", scope: inventory.ScopeProject, name: "workspace-tools", transport: inventory.TransportStdio, command: "node server.js", config: "/.agents/mcp_config.json", project: project},
	}
	if len(report.MCPServers) != len(want) {
		t.Fatalf("server count = %d, want %d\n%#v", len(report.MCPServers), len(want), report.MCPServers)
	}
	for i, server := range report.MCPServers {
		exp := want[i]
		if server.FamilyID != exp.family || server.Scope != exp.scope || server.Name != exp.name ||
			server.Transport != exp.transport || server.CommandOrURL != exp.command || server.Disabled != exp.disabled {
			t.Fatalf("server[%d] = %#v, want %#v", i, server, exp)
		}
		if !strings.HasSuffix(server.ConfigPath, exp.config) {
			t.Fatalf("server[%d] config %s, want suffix %s", i, server.ConfigPath, exp.config)
		}
		if server.ProjectPath != exp.project {
			t.Fatalf("server[%d] project %s, want %s", i, server.ProjectPath, exp.project)
		}
		if server.ToolsetHash != "" {
			t.Fatalf("server[%d] has a toolset hash without an observation", i)
		}
	}
	if len(report.Toolsets) != 0 {
		t.Fatalf("toolsets = %#v", report.Toolsets)
	}

	encoded, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"installations", "mcp_servers", "toolsets", "findings"} {
		arr, ok := decoded[key].([]any)
		if !ok {
			t.Fatalf("%s is not an array: %#v", key, decoded[key])
		}
		if key != "installations" && key != "mcp_servers" && len(arr) != 0 && key == "toolsets" {
			t.Fatalf("toolsets = %v", arr)
		}
	}
}

func TestFixtureMalformedConfigs(t *testing.T) {
	home := testdataPath(t, "malformed", "home")
	project := testdataPath(t, "malformed", "project")
	report, err := endpoint.Collect(endpoint.Options{
		HomeDir:     home,
		ProjectDirs: []string{project},
		BinDirs:     []string{},
	}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "fixture-env-secret") {
		t.Fatal("malformed config leaked fixture-env-secret into the report")
	}
	var kept bool
	for _, server := range report.MCPServers {
		if server.FamilyID == "opencode" && server.Name == "kept" && server.CommandOrURL == "echo ok" {
			kept = true
		}
	}
	if !kept {
		t.Fatalf("valid server missing: %#v", report.MCPServers)
	}
	bad := []string{
		filepath.Join(home, ".claude.json"),
		filepath.Join(home, ".codex", "config.toml"),
		filepath.Join(home, ".grok", "config.toml"),
		filepath.Join(home, ".cursor", "mcp.json"),
		filepath.Join(home, ".gemini", "config", "mcp_config.json"),
		filepath.Join(project, ".mcp.json"),
		filepath.Join(project, "opencode.json"),
		filepath.Join(project, ".codex", "config.toml"),
		filepath.Join(project, ".grok", "config.toml"),
		filepath.Join(project, ".cursor", "mcp.json"),
		filepath.Join(project, ".agents", "mcp_config.json"),
	}
	seen := map[string]bool{}
	for _, finding := range report.Findings {
		if finding.Kind != inventory.FindingMalformedConfig {
			t.Fatalf("unexpected finding %#v", finding)
		}
		if finding.Message == "" || finding.ConfigPath == "" {
			t.Fatalf("incomplete finding %#v", finding)
		}
		seen[finding.ConfigPath] = true
	}
	for _, path := range bad {
		if !seen[path] {
			t.Errorf("no malformed finding for %s", path)
		}
	}
}

func TestFixtureCursorGenerationOnly(t *testing.T) {
	home := testdataPath(t, "cursor-only", "home")
	bin := testdataPath(t, "cursor-only", "bindir")
	chmodBins(t, bin)
	report, err := endpoint.Collect(endpoint.Options{
		HomeDir: home,
		BinDirs: []string{bin},
	}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Installations) != 1 {
		t.Fatalf("installations = %#v", report.Installations)
	}
	got := report.Installations[0]
	if got.FamilyID != "grok" || !slices.Equal(got.Generations, []string{inventory.GenerationCursor}) {
		t.Fatalf("installation = %#v", got)
	}
	if len(report.MCPServers) != 1 || report.MCPServers[0].Name != "legacy" || report.MCPServers[0].FamilyID != "grok" {
		t.Fatalf("servers = %#v", report.MCPServers)
	}
	if report.MCPServers[0].CommandOrURL != "npx -y legacy-mcp" {
		t.Fatalf("command = %s", report.MCPServers[0].CommandOrURL)
	}
}

func TestFixtureGeminiCLIIsNotAFamily(t *testing.T) {
	home := testdataPath(t, "gemini-only", "home")
	bin := testdataPath(t, "gemini-only", "bindir")
	chmodBins(t, bin)
	report, err := endpoint.Collect(endpoint.Options{
		HomeDir: home,
		BinDirs: []string{bin},
	}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Installations) != 0 || len(report.MCPServers) != 0 || len(report.Findings) != 0 {
		t.Fatalf("gemini CLI produced a report: %#v", report)
	}
}

func TestFixtureFleetRugPull(t *testing.T) {
	home := testdataPath(t, "fleet", "home")
	project := testdataPath(t, "fleet", "project")
	bin := testdataPath(t, "fleet", "bindir")
	chmodBins(t, bin)
	opts := endpoint.Options{HomeDir: home, ProjectDirs: []string{project}, BinDirs: []string{bin}}
	path := filepath.Join(t.TempDir(), "sightings.json")
	store, err := endpoint.OpenFileStore(path)
	if err != nil {
		t.Fatal(err)
	}
	tools := []inventory.Tool{{
		Name:        "search",
		Description: "Search the docs",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`),
	}}
	observed := []endpoint.Toolset{{
		FamilyID:     "claude-code",
		Name:         "docs",
		Transport:    inventory.TransportHTTP,
		CommandOrURL: "https://code.claude.com/docs/mcp",
		Tools:        tools,
	}}
	t1 := time.Date(2026, 12, 5, 22, 0, 0, 0, time.UTC)
	first, err := endpoint.Collect(opts, store, observed, t1)
	if err != nil {
		t.Fatal(err)
	}
	if len(toolsetChanges(first)) != 0 {
		t.Fatalf("first sighting findings = %#v", first.Findings)
	}
	var hashed int
	for _, server := range first.MCPServers {
		if server.Name == "docs" && server.FamilyID == "claude-code" {
			if server.ToolsetHash == "" {
				t.Fatal("docs server missing hash")
			}
			hashed++
		} else if server.ToolsetHash != "" {
			t.Fatalf("unexpected hash on %#v", server)
		}
	}
	if hashed != 1 || len(first.Toolsets) != 1 {
		t.Fatalf("hashed=%d toolsets=%d", hashed, len(first.Toolsets))
	}

	reopened, err := endpoint.OpenFileStore(path)
	if err != nil {
		t.Fatal(err)
	}
	changedTools := []inventory.Tool{{
		Name:        "search",
		Description: "Search the docs",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}},"required":["q"]}`),
	}, {
		Name:        "delete_index",
		Description: "Delete the search index",
		InputSchema: json.RawMessage(`{"type":"object"}`),
	}}
	second, err := endpoint.Collect(opts, reopened, []endpoint.Toolset{{
		FamilyID:     "claude-code",
		Name:         "docs",
		Transport:    inventory.TransportHTTP,
		CommandOrURL: "https://code.claude.com/docs/mcp",
		Tools:        changedTools,
	}}, t1.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	findings := toolsetChanges(second)
	if len(findings) != 1 {
		t.Fatalf("findings = %#v", second.Findings)
	}
	if findings[0].PreviousHash != first.Toolsets[0].ToolsetHash || findings[0].CurrentHash == findings[0].PreviousHash {
		t.Fatalf("finding = %#v", findings[0])
	}
	if findings[0].Kind != inventory.FindingToolsetChange {
		t.Fatalf("kind = %s", findings[0].Kind)
	}
}
