package harness

// Family is one coding-agent product line. Inventory and the test rig record
// a single family id per product line.
//
// Cursor CLI and Grok Build TUI are the family "grok". Cursor was rebranded
// Grok Build on 2026-11-30, and both generations are detected as that family.
// Gemini CLI is not a family.
type Family struct {
	ID          string
	DisplayName string
	Aliases     []string
}

// families is the MVP harness set. Gemini CLI is intentionally absent.
var families = []Family{
	{ID: "claude-code", DisplayName: "Claude Code"},
	{ID: "opencode", DisplayName: "OpenCode"},
	{ID: "codex", DisplayName: "Codex"},
	{ID: "grok", DisplayName: "Grok Build TUI", Aliases: []string{"cursor"}},
	{ID: "agy", DisplayName: "Antigravity"},
}

// All returns the harness families in stable order.
func All() []Family {
	out := make([]Family, len(families))
	for i, family := range families {
		out[i] = clone(family)
	}
	return out
}

// Lookup finds a family by id or alias. Matching is case-sensitive.
// Unknown names, including "gemini-cli", return false.
func Lookup(name string) (Family, bool) {
	for _, family := range families {
		if family.ID == name {
			return clone(family), true
		}
		for _, alias := range family.Aliases {
			if alias == name {
				return clone(family), true
			}
		}
	}
	return Family{}, false
}

func clone(family Family) Family {
	if family.Aliases != nil {
		family.Aliases = append([]string(nil), family.Aliases...)
	}
	return family
}

// sdkFamilies are server-side agents built on an agent SDK rather than a
// desktop harness. The endpoint inventory does not scan for them (they are
// not in All); they report model usage straight to the spend service.
var sdkFamilies = []Family{
	{ID: "langgraph", DisplayName: "LangGraph agent (SDK)"},
}

// SDK returns the server-side SDK agent families in stable order.
func SDK() []Family {
	out := make([]Family, len(sdkFamilies))
	for i, family := range sdkFamilies {
		out[i] = clone(family)
	}
	return out
}

// LookupUsage resolves a harness id for usage accounting and budgets:
// endpoint harness families first (with aliases), then SDK agent families.
func LookupUsage(name string) (Family, bool) {
	if family, ok := Lookup(name); ok {
		return family, true
	}
	for _, family := range sdkFamilies {
		if family.ID == name {
			return clone(family), true
		}
	}
	return Family{}, false
}
