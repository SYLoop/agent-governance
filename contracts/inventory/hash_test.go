package inventory_test

import (
	"encoding/json"
	"testing"

	"github.com/yansigit/agent-governance/contracts/inventory"
)

func TestHashToolsStableVector(t *testing.T) {
	// Independent of encoding/json map order: names sort, object keys sort,
	// and the digest is SHA-256 of the canonical records.
	tools := []inventory.Tool{
		{
			Name:        "write",
			Description: "Write a file",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"text":{"type":"string"},"path":{"type":"string"}},"required":["path"]}`),
		},
		{
			Name:        "read",
			Description: "Read a file",
			InputSchema: json.RawMessage(`{"required":["path"],"type":"object","properties":{"path":{"type":"string"}}}`),
		},
	}
	got, err := inventory.HashTools(tools)
	if err != nil {
		t.Fatal(err)
	}
	const want = "916cea27304f390bcac1259b5448bd5fbfce27dea09c9e954223e8688d436bdf"
	if got != want {
		t.Fatalf("HashTools = %s, want %s", got, want)
	}

	reordered := []inventory.Tool{
		{
			Name:        "read",
			Description: "Read a file",
			InputSchema: json.RawMessage(`{"properties":{"path":{"type":"string"}},"type":"object","required":["path"]}`),
		},
		{
			Name:        "write",
			Description: "Write a file",
			InputSchema: json.RawMessage(`{"required":["path"],"properties":{"path":{"type":"string"},"text":{"type":"string"}},"type":"object"}`),
		},
	}
	again, err := inventory.HashTools(reordered)
	if err != nil {
		t.Fatal(err)
	}
	if again != want {
		t.Fatalf("reordered HashTools = %s, want %s", again, want)
	}
}

func TestHashToolsEmptyList(t *testing.T) {
	got, err := inventory.HashTools(nil)
	if err != nil {
		t.Fatal(err)
	}
	const want = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
	if got != want {
		t.Fatalf("empty HashTools = %s, want %s", got, want)
	}
	empty, err := inventory.HashTools([]inventory.Tool{})
	if err != nil {
		t.Fatal(err)
	}
	if empty != want {
		t.Fatalf("zero-length HashTools = %s, want %s", empty, want)
	}
}

func TestHashToolsSchemaEscapingAndUnicode(t *testing.T) {
	html, err := inventory.HashTools([]inventory.Tool{{
		Name:        "t",
		InputSchema: json.RawMessage(`{"type":"string","default":"a < b & c"}`),
	}})
	if err != nil {
		t.Fatal(err)
	}
	const wantHTML = "ee718fd45b7ae1453b7279be5cb9350bd375571a718776a02d39327a448588fc"
	if html != wantHTML {
		t.Fatalf("html schema hash = %s, want %s", html, wantHTML)
	}

	uni, err := inventory.HashTools([]inventory.Tool{{
		Name:        "t",
		Description: "read café",
		InputSchema: json.RawMessage(`{"type":"string","title":"café"}`),
	}})
	if err != nil {
		t.Fatal(err)
	}
	const wantUni = "dbc9cb1a932da1fe0f68258d00552445c19e0cc8a29b12cf6f6e7468b458b1c7"
	if uni != wantUni {
		t.Fatalf("unicode hash = %s, want %s", uni, wantUni)
	}
}

func TestHashToolsRejectsEmptyNameAndBadSchema(t *testing.T) {
	if _, err := inventory.HashTools([]inventory.Tool{{Name: ""}}); err == nil {
		t.Fatal("expected error for empty tool name")
	}
	if _, err := inventory.HashTools([]inventory.Tool{{
		Name:        "read",
		InputSchema: json.RawMessage(`{"type"`),
	}}); err == nil {
		t.Fatal("expected error for invalid schema")
	}
	if _, err := inventory.HashTools([]inventory.Tool{{
		Name:        "read",
		InputSchema: json.RawMessage(`{"type":"object"} trailing`),
	}}); err == nil {
		t.Fatal("expected error for trailing schema junk")
	}
}

func TestHashToolsDefinitionChange(t *testing.T) {
	base := []inventory.Tool{{
		Name:        "read",
		Description: "Read a file",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`),
	}}
	baseHash, err := inventory.HashTools(base)
	if err != nil {
		t.Fatal(err)
	}
	changedDesc := []inventory.Tool{{
		Name:        "read",
		Description: "Read a file.",
		InputSchema: base[0].InputSchema,
	}}
	descHash, err := inventory.HashTools(changedDesc)
	if err != nil {
		t.Fatal(err)
	}
	if descHash == baseHash {
		t.Fatal("description change did not change the hash")
	}
	changedSchema := []inventory.Tool{{
		Name:        "read",
		Description: "Read a file",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path","mode"]}`),
	}}
	schemaHash, err := inventory.HashTools(changedSchema)
	if err != nil {
		t.Fatal(err)
	}
	if schemaHash == baseHash {
		t.Fatal("schema change did not change the hash")
	}
	added := append(append([]inventory.Tool{}, base...), inventory.Tool{
		Name:        "write",
		Description: "Write a file",
		InputSchema: json.RawMessage(`{"type":"object"}`),
	})
	addedHash, err := inventory.HashTools(added)
	if err != nil {
		t.Fatal(err)
	}
	if addedHash == baseHash {
		t.Fatal("added tool did not change the hash")
	}
}
