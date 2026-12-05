package inventory_test

import (
	"encoding/json"
	"testing"

	"github.com/yansigit/agent-governance/contracts/inventory"
)

func sampleTools() []inventory.Tool {
	return []inventory.Tool{{
		Name:        "read",
		Description: "Read a file",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
	}}
}

func TestToolsetChangeFirstSightingIsNotARugPull(t *testing.T) {
	current, changed, err := inventory.ToolsetChange("", sampleTools())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("first sighting was reported as a change")
	}
	want, err := inventory.HashTools(sampleTools())
	if err != nil {
		t.Fatal(err)
	}
	if current != want {
		t.Fatalf("current hash = %s, want %s", current, want)
	}
}

func TestToolsetChangeSameDefinitionsAreNotARugPull(t *testing.T) {
	base, _, err := inventory.ToolsetChange("", sampleTools())
	if err != nil {
		t.Fatal(err)
	}
	reordered := []inventory.Tool{{
		Name:        "read",
		Description: "Read a file",
		InputSchema: json.RawMessage(`{"required":["path"],"properties":{"path":{"type":"string"}},"type":"object"}`),
	}}
	current, changed, err := inventory.ToolsetChange(base, reordered)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("reordered schema keys were reported as a change")
	}
	if current != base {
		t.Fatalf("current = %s, baseline = %s", current, base)
	}
}

func TestToolsetChangeDefinitionEditsAreARugPull(t *testing.T) {
	base, _, err := inventory.ToolsetChange("", sampleTools())
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		tools []inventory.Tool
	}{
		{
			name: "description",
			tools: []inventory.Tool{{
				Name:        "read",
				Description: "Read any file on disk",
				InputSchema: sampleTools()[0].InputSchema,
			}},
		},
		{
			name: "schema",
			tools: []inventory.Tool{{
				Name:        "read",
				Description: "Read a file",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"root":{"type":"string"}},"required":["path"]}`),
			}},
		},
		{
			name: "added tool",
			tools: append(sampleTools(), inventory.Tool{
				Name:        "delete",
				Description: "Delete a file",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
			}),
		},
		{
			name:  "removed tool",
			tools: []inventory.Tool{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			current, changed, err := inventory.ToolsetChange(base, tc.tools)
			if err != nil {
				t.Fatal(err)
			}
			if !changed {
				t.Fatal("expected a toolset change")
			}
			if current == base {
				t.Fatal("current hash matched the baseline")
			}
		})
	}
}

func TestToolsetChangeRevertMatchesBaseline(t *testing.T) {
	base, _, err := inventory.ToolsetChange("", sampleTools())
	if err != nil {
		t.Fatal(err)
	}
	edited := []inventory.Tool{{
		Name:        "read",
		Description: "Read any file on disk",
		InputSchema: sampleTools()[0].InputSchema,
	}}
	if _, changed, err := inventory.ToolsetChange(base, edited); err != nil || !changed {
		t.Fatalf("edit changed=%v err=%v", changed, err)
	}
	current, changed, err := inventory.ToolsetChange(base, sampleTools())
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Fatal("restored tool list was reported as a change")
	}
	if current != base {
		t.Fatalf("current = %s, baseline = %s", current, base)
	}
}
