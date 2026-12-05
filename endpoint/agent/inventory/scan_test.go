package inventory_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/inventory"
	endpoint "github.com/yansigit/agent-governance/endpoint/agent/inventory"
)

func TestFormatCommandQuotesArgs(t *testing.T) {
	got := endpoint.FormatCommand("echo", []string{"hello world", ""})
	want := `echo "hello world" ""`
	if got != want {
		t.Fatalf("FormatCommand = %q, want %q", got, want)
	}
	plain := endpoint.FormatCommand("npx", []string{"-y", "@playwright/mcp@latest"})
	if plain != "npx -y @playwright/mcp@latest" {
		t.Fatalf("FormatCommand = %q", plain)
	}
}

func TestSanitizeURLDropsSecrets(t *testing.T) {
	got := endpoint.SanitizeURL("https://user:fixture-env-secret@code.claude.com/docs/mcp?api_key=fixture-env-secret#frag")
	if got != "https://code.claude.com/docs/mcp" {
		t.Fatalf("SanitizeURL = %q", got)
	}
	if strings.Contains(got, "fixture-env-secret") {
		t.Fatalf("secret leaked into %q", got)
	}
}

func TestOpenCodeJSONCBlockComment(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".config", "opencode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{
	  /* header */
	  "mcp": { "servers": { "kept": { "type": "local", "command": ["echo", "https://example.com"] } } }
	}`
	if err := os.WriteFile(filepath.Join(dir, "opencode.jsonc"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := endpoint.Collect(endpoint.Options{HomeDir: home, BinDirs: []string{}}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.MCPServers) != 1 || report.MCPServers[0].CommandOrURL != "echo https://example.com" {
		t.Fatalf("servers = %#v findings = %#v", report.MCPServers, report.Findings)
	}
}

func TestCollectRequiresHome(t *testing.T) {
	if _, err := endpoint.Collect(endpoint.Options{}, nil, nil, time.Time{}); err == nil {
		t.Fatal("expected an error for an empty home")
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if _, err := endpoint.Collect(endpoint.Options{HomeDir: missing, BinDirs: []string{}}, nil, nil, time.Time{}); err == nil {
		t.Fatal("expected an error for a missing home")
	}
}

func TestCollectSkipsMissingProject(t *testing.T) {
	home := t.TempDir()
	missing := filepath.Join(t.TempDir(), "no-such-project")
	report, err := endpoint.Collect(endpoint.Options{
		HomeDir:     home,
		ProjectDirs: []string{missing},
		BinDirs:     []string{},
	}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Installations) != 0 || len(report.MCPServers) != 0 || len(report.Findings) != 0 {
		t.Fatalf("unexpected report: %#v", report)
	}
}

func TestCollectDoesNotExecuteBinariesOrSearchPATHWhenBinDirsSet(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(root, "executed")
	script := "#!/bin/sh\ntouch " + marker + "\n"
	claude := filepath.Join(bin, "claude")
	if err := os.WriteFile(claude, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	report, err := endpoint.Collect(endpoint.Options{HomeDir: home, BinDirs: []string{}}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Installations) != 0 {
		t.Fatalf("empty BinDirs searched PATH: %#v", report.Installations)
	}

	report, err = endpoint.Collect(endpoint.Options{HomeDir: home, BinDirs: []string{bin}}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Installations) != 1 || report.Installations[0].FamilyID != "claude-code" {
		t.Fatalf("installations = %#v", report.Installations)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("binary was executed, marker err=%v", err)
	}
}

func TestCollectPATHWhenBinDirsNil(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "bin")
	home := filepath.Join(root, "home")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	report, err := endpoint.Collect(endpoint.Options{HomeDir: home}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Installations) != 1 || report.Installations[0].FamilyID != "opencode" {
		t.Fatalf("installations = %#v", report.Installations)
	}
}

func TestDirectoryOnlySignals(t *testing.T) {
	cases := []struct {
		name       string
		rel        string
		family     string
		generation string
	}{
		{name: "claude", rel: ".claude", family: "claude-code"},
		{name: "codex", rel: ".codex", family: "codex"},
		{name: "grok", rel: ".grok", family: "grok", generation: inventory.GenerationGrok},
		{name: "cursor", rel: ".cursor", family: "grok", generation: inventory.GenerationCursor},
		{name: "agy", rel: filepath.Join(".gemini", "antigravity-cli"), family: "agy"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.MkdirAll(filepath.Join(home, tc.rel), 0o755); err != nil {
				t.Fatal(err)
			}
			report, err := endpoint.Collect(endpoint.Options{HomeDir: home, BinDirs: []string{}}, nil, nil, time.Time{})
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Installations) != 1 {
				t.Fatalf("installations = %#v", report.Installations)
			}
			got := report.Installations[0]
			if got.FamilyID != tc.family {
				t.Fatalf("family = %s, want %s", got.FamilyID, tc.family)
			}
			if tc.generation != "" && !slices.Contains(got.Generations, tc.generation) {
				t.Fatalf("generations = %v, want %s", got.Generations, tc.generation)
			}
		})
	}

	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".gemini", "settings.json"), []byte(`{"mcpServers":{"nope":{"command":"gemini-mcp"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := endpoint.Collect(endpoint.Options{HomeDir: home, BinDirs: []string{}}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Installations) != 0 || len(report.MCPServers) != 0 {
		t.Fatalf("gemini CLI was inventoried: %#v %#v", report.Installations, report.MCPServers)
	}
}

func TestPartialMalformedEntryKeepsValidServers(t *testing.T) {
	home := t.TempDir()
	body := `{
	  "mcpServers": {
	    "good": {"command": "echo", "args": ["hi"]},
	    "bad": "nope"
	  }
	}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	report, err := endpoint.Collect(endpoint.Options{HomeDir: home, BinDirs: []string{}}, nil, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.MCPServers) != 1 || report.MCPServers[0].Name != "good" || report.MCPServers[0].CommandOrURL != "echo hi" {
		t.Fatalf("servers = %#v", report.MCPServers)
	}
	if len(report.Findings) != 1 || report.Findings[0].Kind != inventory.FindingMalformedConfig {
		t.Fatalf("findings = %#v", report.Findings)
	}
	if !strings.Contains(report.Findings[0].Message, "bad") {
		t.Fatalf("finding message = %q", report.Findings[0].Message)
	}
}

func TestRugPullPositiveAndNegative(t *testing.T) {
	home := t.TempDir()
	body := `{"mcpServers":{"echo":{"command":"echo","args":["hi"]}}}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := endpoint.Options{HomeDir: home, BinDirs: []string{}}
	store := endpoint.NewMemoryStore()
	baseTools := []inventory.Tool{{
		Name:        "read",
		Description: "Read a file",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
	}}
	reordered := []inventory.Tool{{
		Name:        "read",
		Description: "Read a file",
		InputSchema: json.RawMessage(`{"required":["path"],"properties":{"path":{"type":"string"}},"type":"object"}`),
	}}
	edited := []inventory.Tool{{
		Name:        "read",
		Description: "Read any file on disk",
		InputSchema: baseTools[0].InputSchema,
	}}
	added := append(append([]inventory.Tool{}, edited...), inventory.Tool{
		Name:        "delete",
		Description: "Delete a file",
		InputSchema: json.RawMessage(`{"type":"object"}`),
	})
	t1 := time.Date(2026, 12, 5, 22, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Hour)
	t3 := t2.Add(time.Hour)

	first, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: baseTools,
	}}, t1)
	if err != nil {
		t.Fatal(err)
	}
	if findings := toolsetChanges(first); len(findings) != 0 {
		t.Fatalf("first sighting findings = %#v", findings)
	}
	if first.MCPServers[0].ToolsetHash == "" || len(first.Toolsets) != 1 {
		t.Fatalf("missing snapshot: %#v", first)
	}
	baseHash := first.MCPServers[0].ToolsetHash

	same, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: reordered,
	}}, t2)
	if err != nil {
		t.Fatal(err)
	}
	if findings := toolsetChanges(same); len(findings) != 0 {
		t.Fatalf("reordered schema was a rug pull: %#v", findings)
	}
	if same.MCPServers[0].ToolsetHash != baseHash {
		t.Fatalf("hash changed on reorder: %s vs %s", same.MCPServers[0].ToolsetHash, baseHash)
	}

	changed, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: edited,
	}}, t2)
	if err != nil {
		t.Fatal(err)
	}
	findings := toolsetChanges(changed)
	if len(findings) != 1 {
		t.Fatalf("findings = %#v", findings)
	}
	if findings[0].PreviousHash != baseHash || findings[0].CurrentHash == baseHash {
		t.Fatalf("finding hashes = %#v, baseline %s", findings[0], baseHash)
	}
	if findings[0].FirstSeenAt != t1.Format(time.RFC3339) || findings[0].ObservedAt != t2.Format(time.RFC3339) {
		t.Fatalf("finding times = %#v", findings[0])
	}
	if findings[0].FamilyID != "claude-code" || findings[0].ServerName != "echo" {
		t.Fatalf("finding identity = %#v", findings[0])
	}

	third, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: added,
	}}, t3)
	if err != nil {
		t.Fatal(err)
	}
	findings = toolsetChanges(third)
	if len(findings) != 1 || findings[0].PreviousHash != baseHash {
		t.Fatalf("third finding = %#v, baseline %s", findings, baseHash)
	}
	if findings[0].ObservedAt != t3.Format(time.RFC3339) {
		t.Fatalf("observed_at = %s", findings[0].ObservedAt)
	}

	restored, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: baseTools,
	}}, t3)
	if err != nil {
		t.Fatal(err)
	}
	if findings := toolsetChanges(restored); len(findings) != 0 {
		t.Fatalf("restored tool list still flagged: %#v", findings)
	}

	other, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "other", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: edited,
	}}, t3)
	if err != nil {
		t.Fatal(err)
	}
	if findings := toolsetChanges(other); len(findings) != 0 {
		t.Fatalf("unmatched server produced a finding: %#v", findings)
	}
	if len(other.Toolsets) != 0 {
		t.Fatalf("unmatched toolset was snapshotted: %#v", other.Toolsets)
	}
}

func TestRugPullNilStoreHashesWithoutFinding(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{"echo":{"command":"echo","args":["hi"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	tools := []inventory.Tool{{Name: "read", Description: "Read a file", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	report, err := endpoint.Collect(endpoint.Options{HomeDir: home, BinDirs: []string{}}, nil, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: tools,
	}}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	want, err := inventory.HashTools(tools)
	if err != nil {
		t.Fatal(err)
	}
	if report.MCPServers[0].ToolsetHash != want || len(report.Toolsets) != 1 {
		t.Fatalf("hash not attached: %#v", report)
	}
	if len(toolsetChanges(report)) != 0 {
		t.Fatalf("nil store emitted a rug pull: %#v", report.Findings)
	}
}

func TestRugPullFileStoreReopen(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{"echo":{"command":"echo","args":["hi"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sightings.json")
	opts := endpoint.Options{HomeDir: home, BinDirs: []string{}}
	tools := []inventory.Tool{{Name: "read", Description: "Read a file", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	changed := []inventory.Tool{{Name: "read", Description: "Read any file", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	t1 := time.Date(2026, 12, 5, 22, 0, 0, 0, time.UTC)

	store, err := endpoint.OpenFileStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: tools,
	}}, t1); err != nil {
		t.Fatal(err)
	}
	reopened, err := endpoint.OpenFileStore(path)
	if err != nil {
		t.Fatal(err)
	}
	report, err := endpoint.Collect(opts, reopened, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: changed,
	}}, t1.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	findings := toolsetChanges(report)
	if len(findings) != 1 || findings[0].PreviousHash == findings[0].CurrentHash {
		t.Fatalf("reopened store findings = %#v", findings)
	}
}

func TestSameIdentitySharesOneRugPull(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "home")
	project := filepath.Join(root, "project")
	if err := os.Mkdir(home, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"mcpServers":{"echo":{"command":"echo","args":["hi"]}}}`
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".mcp.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	store := endpoint.NewMemoryStore()
	opts := endpoint.Options{HomeDir: home, ProjectDirs: []string{project}, BinDirs: []string{}}
	tools := []inventory.Tool{{Name: "read", Description: "Read a file", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	edited := []inventory.Tool{{Name: "read", Description: "changed", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	now := time.Date(2026, 12, 5, 22, 0, 0, 0, time.UTC)
	if _, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: tools,
	}}, now); err != nil {
		t.Fatal(err)
	}
	report, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: edited,
	}}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.MCPServers) != 2 {
		t.Fatalf("servers = %#v", report.MCPServers)
	}
	for _, server := range report.MCPServers {
		if server.ToolsetHash == "" || server.ToolsetHash != report.MCPServers[0].ToolsetHash {
			t.Fatalf("hash not copied to both entries: %#v", report.MCPServers)
		}
	}
	if len(toolsetChanges(report)) != 1 || len(report.Toolsets) != 1 {
		t.Fatalf("want one finding and one snapshot, got %#v", report)
	}
}

func TestSchemaChangeIsARugPull(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".claude.json"), []byte(`{"mcpServers":{"echo":{"command":"echo","args":["hi"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	store := endpoint.NewMemoryStore()
	opts := endpoint.Options{HomeDir: home, BinDirs: []string{}}
	base := []inventory.Tool{{Name: "read", Description: "Read a file", InputSchema: json.RawMessage(`{"type":"object","required":["path"]}`)}}
	schema := []inventory.Tool{{Name: "read", Description: "Read a file", InputSchema: json.RawMessage(`{"type":"object","required":["path","root"]}`)}}
	now := time.Date(2026, 12, 5, 22, 0, 0, 0, time.UTC)
	if _, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: base,
	}}, now); err != nil {
		t.Fatal(err)
	}
	report, err := endpoint.Collect(opts, store, []endpoint.Toolset{{
		FamilyID: "claude-code", Name: "echo", Transport: inventory.TransportStdio, CommandOrURL: "echo hi", Tools: schema,
	}}, now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(toolsetChanges(report)) != 1 {
		t.Fatalf("schema change findings = %#v", report.Findings)
	}
}

func toolsetChanges(report inventory.Report) []inventory.Finding {
	var out []inventory.Finding
	for _, finding := range report.Findings {
		if finding.Kind == inventory.FindingToolsetChange {
			out = append(out, finding)
		}
	}
	return out
}
