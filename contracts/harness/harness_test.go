package harness_test

import (
	"reflect"
	"testing"

	"github.com/SYProds/agent-governance/contracts/harness"
)

func TestAllFamilies(t *testing.T) {
	want := []harness.Family{
		{ID: "claude-code", DisplayName: "Claude Code"},
		{ID: "opencode", DisplayName: "OpenCode"},
		{ID: "codex", DisplayName: "Codex"},
		{ID: "grok", DisplayName: "Grok Build TUI", Aliases: []string{"cursor"}},
		{ID: "agy", DisplayName: "Antigravity"},
	}
	got := harness.All()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("All() = %#v, want %#v", got, want)
	}
}

func TestIDsAndAliasesDoNotCollide(t *testing.T) {
	seen := map[string]string{}
	for _, f := range harness.All() {
		if prev, ok := seen[f.ID]; ok {
			t.Fatalf("id %q collides with %q", f.ID, prev)
		}
		seen[f.ID] = f.ID
		for _, alias := range f.Aliases {
			if prev, ok := seen[alias]; ok {
				t.Fatalf("alias %q of %q collides with %q", alias, f.ID, prev)
			}
			seen[alias] = f.ID
		}
	}
}

func TestLookup(t *testing.T) {
	cases := []struct {
		name   string
		ok     bool
		family string
	}{
		{name: "claude-code", ok: true, family: "claude-code"},
		{name: "opencode", ok: true, family: "opencode"},
		{name: "codex", ok: true, family: "codex"},
		{name: "grok", ok: true, family: "grok"},
		{name: "cursor", ok: true, family: "grok"},
		{name: "agy", ok: true, family: "agy"},
		{name: "gemini-cli", ok: false},
		{name: "gemini", ok: false},
		{name: "Cursor", ok: false},
		{name: "Grok", ok: false},
		{name: "", ok: false},
	}
	for _, tc := range cases {
		name := tc.name
		if name == "" {
			name = "empty"
		}
		t.Run(name, func(t *testing.T) {
			got, ok := harness.Lookup(tc.name)
			if ok != tc.ok {
				t.Fatalf("Lookup(%q) ok = %v, want %v", tc.name, ok, tc.ok)
			}
			if !tc.ok {
				if !reflect.DeepEqual(got, harness.Family{}) {
					t.Fatalf("Lookup(%q) = %#v, want zero family", tc.name, got)
				}
				return
			}
			if got.ID != tc.family {
				t.Fatalf("Lookup(%q).ID = %q, want %q", tc.name, got.ID, tc.family)
			}
		})
	}
}

func TestSDKFamiliesAreUsageOnly(t *testing.T) {
	if _, ok := harness.Lookup("langgraph"); ok {
		t.Fatal("SDK family must not be an endpoint harness (inventory scans All)")
	}
	got, ok := harness.LookupUsage("langgraph")
	if !ok || got.ID != "langgraph" {
		t.Fatalf("LookupUsage(langgraph) = %#v, %v", got, ok)
	}
	if got, ok := harness.LookupUsage("cursor"); !ok || got.ID != "grok" {
		t.Fatalf("LookupUsage(cursor) = %#v, %v", got, ok)
	}
	if _, ok := harness.LookupUsage("gemini-cli"); ok {
		t.Fatal("gemini-cli must stay unknown")
	}
	for _, f := range harness.SDK() {
		for _, e := range harness.All() {
			if f.ID == e.ID {
				t.Fatalf("SDK id %q collides with endpoint family", f.ID)
			}
		}
	}
}
