package inventory_test

import (
	"encoding/json"
	"testing"

	"github.com/yansigit/agent-governance/contracts/inventory"
)

func TestReportJSONShape(t *testing.T) {
	report := inventory.Report{
		SchemaVersion: inventory.SchemaVersion,
		Installations: []inventory.Installation{{
			FamilyID:    "grok",
			DisplayName: "Grok Build TUI",
			Generations: []string{inventory.GenerationCursor, inventory.GenerationGrok},
			Evidence: []inventory.Evidence{{
				Kind:       inventory.EvidenceBinary,
				Path:       "/home/dev/bin/grok",
				Generation: inventory.GenerationGrok,
			}},
		}},
		MCPServers: []inventory.MCPServer{{
			FamilyID:     "claude-code",
			Name:         "docs",
			Transport:    inventory.TransportHTTP,
			CommandOrURL: "https://example.com/mcp",
			Scope:        inventory.ScopeGlobal,
			ConfigPath:   "/home/dev/.claude.json",
			Disabled:     false,
			ToolsetHash:  "abc",
		}},
		Toolsets: []inventory.ToolsetSnapshot{{
			FamilyID:     "claude-code",
			Name:         "docs",
			Transport:    inventory.TransportHTTP,
			CommandOrURL: "https://example.com/mcp",
			ToolsetHash:  "abc",
			Tools: []inventory.Tool{{
				Name:        "search",
				Description: "Search docs",
			}},
		}},
		Findings: []inventory.Finding{{
			Kind:         inventory.FindingToolsetChange,
			FamilyID:     "claude-code",
			ServerName:   "docs",
			Transport:    inventory.TransportHTTP,
			CommandOrURL: "https://example.com/mcp",
			PreviousHash: "old",
			CurrentHash:  "abc",
			FirstSeenAt:  "2026-12-05T00:00:00Z",
			ObservedAt:   "2026-12-05T01:00:00Z",
		}},
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"schema_version", "installations", "mcp_servers", "toolsets", "findings"} {
		if _, ok := decoded[key]; !ok {
			t.Errorf("report JSON missing %q in %s", key, raw)
		}
	}
	if decoded["schema_version"] != float64(inventory.SchemaVersion) {
		t.Fatalf("schema_version = %v", decoded["schema_version"])
	}

	servers := decoded["mcp_servers"].([]any)
	server := servers[0].(map[string]any)
	for _, key := range []string{"family_id", "name", "transport", "command_or_url", "scope", "config_path", "disabled", "toolset_hash"} {
		if _, ok := server[key]; !ok {
			t.Errorf("mcp server JSON missing %q", key)
		}
	}
	if _, ok := server["env"]; ok {
		t.Fatal("mcp server JSON includes env")
	}

	findings := decoded["findings"].([]any)
	finding := findings[0].(map[string]any)
	if finding["kind"] != inventory.FindingToolsetChange {
		t.Fatalf("finding kind = %v", finding["kind"])
	}
	for _, key := range []string{"previous_hash", "current_hash", "first_seen_at", "observed_at", "server_name"} {
		if _, ok := finding[key]; !ok {
			t.Errorf("finding JSON missing %q", key)
		}
	}

	var round inventory.Report
	if err := json.Unmarshal(raw, &round); err != nil {
		t.Fatal(err)
	}
	if round.Installations[0].FamilyID != "grok" || round.MCPServers[0].Name != "docs" {
		t.Fatalf("round trip = %#v", round)
	}
	if round.Findings[0].Kind != inventory.FindingToolsetChange {
		t.Fatalf("round trip finding = %#v", round.Findings[0])
	}
}
