package policy

import (
	"errors"
	"testing"
)

func TestModelAllowsHarnessAndDeniesOther(t *testing.T) {
	doc := Document{Models: &ModelPolicy{
		Default: EffectDeny,
		Rules: []ModelRule{
			{Harness: "claude-code", Model: "claude-*", Effect: EffectAllow},
			{Harness: "grok", Provider: "openai", Effect: EffectDeny},
		},
	}}
	got := mustModels(t, doc, []ModelUsage{
		{Harness: "claude-code", Model: "claude-sonnet-4"},
		{Harness: "claude-code", Model: "gpt-5"},
		{Harness: "cursor", Model: "gpt-5", Provider: "openai"},
		{Harness: "grok", Model: "grok-4"},
	})
	if got.Decisions[0].Effect != string(EffectAllow) || got.Decisions[0].Reason != ReasonAllow || got.Decisions[0].Provider != "anthropic" {
		t.Fatalf("claude = %+v", got.Decisions[0])
	}
	if got.Decisions[1].Effect != string(EffectDeny) || got.Decisions[1].Reason != ReasonDefault {
		t.Fatalf("gpt on claude = %+v", got.Decisions[1])
	}
	if got.Decisions[2].Effect != string(EffectDeny) || got.Decisions[2].Reason != ReasonDeny || got.Decisions[2].RuleIndex != 1 {
		t.Fatalf("cursor alias = %+v", got.Decisions[2])
	}
	if got.Decisions[3].Effect != string(EffectDeny) || got.Decisions[3].Reason != ReasonDefault || got.Decisions[3].Provider != "xai" {
		t.Fatalf("grok default = %+v", got.Decisions[3])
	}
}

func TestModelProviderDerivation(t *testing.T) {
	doc := Document{Models: &ModelPolicy{
		Rules: []ModelRule{{Provider: "Anthropic", Effect: EffectAllow}},
	}}
	got := mustModels(t, doc, []ModelUsage{
		{Harness: "claude-code", Model: "anthropic/claude-sonnet"},
		{Harness: "opencode", Model: "local-llama"},
		{Model: "gemini-2.5-pro"},
		{Model: "custom", Provider: "OpenAI"},
	})
	if got.Decisions[0].Effect != string(EffectAllow) || got.Decisions[0].Provider != "anthropic" {
		t.Fatalf("slash = %+v", got.Decisions[0])
	}
	if got.Decisions[1].Effect != string(EffectDeny) || got.Decisions[1].Provider != "" || got.Decisions[1].Reason != ReasonDefault {
		t.Fatalf("local = %+v", got.Decisions[1])
	}
	if got.Decisions[2].Provider != "google" || got.Decisions[2].Effect != string(EffectDeny) {
		t.Fatalf("gemini = %+v", got.Decisions[2])
	}
	if got.Decisions[3].Effect != string(EffectDeny) || got.Decisions[3].Provider != "openai" {
		t.Fatalf("explicit = %+v", got.Decisions[3])
	}
}

func TestModelFirstMatchWins(t *testing.T) {
	doc := Document{Models: &ModelPolicy{
		Default: EffectDeny,
		Rules: []ModelRule{
			{Model: "claude-*", Effect: EffectAllow},
			{Model: "claude-opus", Effect: EffectDeny},
		},
	}}
	got := mustModels(t, doc, []ModelUsage{{Model: "claude-opus"}})
	if got.Decisions[0].Effect != string(EffectAllow) || got.Decisions[0].RuleIndex != 0 {
		t.Fatalf("decision = %+v", got.Decisions[0])
	}
}

func TestModelWildcardDoesNotCrossSlash(t *testing.T) {
	doc := Document{Models: &ModelPolicy{
		Rules: []ModelRule{{Model: "*", Effect: EffectAllow}},
	}}
	star := mustModels(t, doc, []ModelUsage{{Model: "openai/gpt-5"}})
	if star.Decisions[0].Reason != ReasonDefault {
		t.Fatalf("* = %+v", star.Decisions[0])
	}
	wide := Document{Models: &ModelPolicy{Rules: []ModelRule{{Model: "**", Effect: EffectAllow}}}}
	any := mustModels(t, wide, []ModelUsage{{Model: "openai/gpt-5"}})
	if any.Decisions[0].Effect != string(EffectAllow) {
		t.Fatalf("** = %+v", any.Decisions[0])
	}
}

func TestModelEmptyIDDoesNotMatchWildcard(t *testing.T) {
	doc := Document{Models: &ModelPolicy{Rules: []ModelRule{{Model: "**", Effect: EffectAllow}}}}
	got := mustModels(t, doc, []ModelUsage{{Harness: "grok"}})
	if got.Decisions[0].Reason != ReasonDefault || got.Decisions[0].Effect != string(EffectDeny) {
		t.Fatalf("decision = %+v", got.Decisions[0])
	}
}

func TestModelAbsentSectionIsUnset(t *testing.T) {
	got := mustModels(t, Document{Default: EffectAllow}, []ModelUsage{{Model: "claude-sonnet-4"}})
	if got.Configured || got.Decisions[0].Effect != DecisionUnset || got.Decisions[0].Reason != ReasonNotConfigured {
		t.Fatalf("eval = %+v", got)
	}
}

func TestModelDefaultAllow(t *testing.T) {
	got := mustModels(t, Document{Models: &ModelPolicy{Default: EffectAllow}}, []ModelUsage{{Model: "anything"}})
	if got.Decisions[0].Effect != string(EffectAllow) || got.Decisions[0].Reason != ReasonDefault {
		t.Fatalf("decision = %+v", got.Decisions[0])
	}
}

func TestModelRejectsInvalid(t *testing.T) {
	cases := []*ModelPolicy{
		{Default: EffectHold},
		{Rules: []ModelRule{{Effect: EffectHold}}},
		{Rules: []ModelRule{{Harness: "claude-*", Effect: EffectAllow}}},
		{Rules: []ModelRule{{Model: "[", Effect: EffectDeny}}},
		{Rules: []ModelRule{{Provider: "open ai", Effect: EffectAllow}}},
	}
	for _, list := range cases {
		if err := Validate(Document{Models: list}); !errors.Is(err, ErrInvalid) {
			t.Fatalf("policy %+v err = %v", list, err)
		}
	}
}

func TestModelHarnessStarMatchesAll(t *testing.T) {
	doc := Document{Models: &ModelPolicy{
		Default: EffectDeny,
		Rules:   []ModelRule{{Harness: "*", Effect: EffectAllow}},
	}}
	got := mustModels(t, doc, []ModelUsage{{Harness: "agy", Model: "local"}})
	if got.Decisions[0].Effect != string(EffectAllow) {
		t.Fatalf("decision = %+v", got.Decisions[0])
	}
}

func mustModels(t *testing.T, doc Document, usages []ModelUsage) ModelEvaluation {
	t.Helper()
	got, err := EvaluateModels(doc, usages)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Decisions) != len(usages) {
		t.Fatalf("decisions = %d", len(got.Decisions))
	}
	return got
}
