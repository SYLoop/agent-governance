package policy

import (
	"errors"
	"testing"
)

func TestEvaluateDenyByCommandClass(t *testing.T) {
	doc := Document{
		Default: EffectAllow,
		Rules: []Rule{{
			Effect:       EffectDeny,
			CommandClass: "terraform-destroy",
		}},
	}
	got, err := Evaluate(doc, Action{CommandClass: "terraform-destroy", Tool: "shell", Path: "/repo"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Effect != EffectDeny || got.RuleIndex != 0 {
		t.Fatalf("decision = %+v", got)
	}
}

func TestEvaluateHoldMatchesPathAndFallsThrough(t *testing.T) {
	doc := Document{
		Default: EffectAllow,
		Rules: []Rule{
			{Effect: EffectHold, CommandClass: "recursive-delete", PathGlob: "/workspace/**"},
			{Effect: EffectDeny, CommandClass: "recursive-delete"},
		},
	}
	inside, err := Evaluate(doc, Action{CommandClass: "recursive-delete", Path: "/workspace/src/main.go"})
	if err != nil {
		t.Fatal(err)
	}
	if inside.Effect != EffectHold || inside.RuleIndex != 0 {
		t.Fatalf("inside = %+v", inside)
	}
	outside, err := Evaluate(doc, Action{CommandClass: "recursive-delete", Path: "/etc/passwd"})
	if err != nil {
		t.Fatal(err)
	}
	if outside.Effect != EffectDeny || outside.RuleIndex != 1 {
		t.Fatalf("outside = %+v", outside)
	}
}

func TestEvaluateFirstMatchWins(t *testing.T) {
	doc := Document{
		Default: EffectDeny,
		Rules: []Rule{
			{Effect: EffectAllow, Tool: "read"},
			{Effect: EffectDeny, Tool: "read"},
		},
	}
	got, err := Evaluate(doc, Action{Tool: "read"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Effect != EffectAllow || got.RuleIndex != 0 {
		t.Fatalf("decision = %+v", got)
	}
}

func TestEvaluateDefaultDenyWhenUnset(t *testing.T) {
	got, err := Evaluate(Document{}, Action{CommandClass: "shell"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Effect != EffectDeny || got.RuleIndex != -1 {
		t.Fatalf("decision = %+v", got)
	}
}

func TestEvaluateModelAndToolConstraints(t *testing.T) {
	doc := Document{
		Default: EffectDeny,
		Rules: []Rule{{
			Effect: EffectAllow,
			Tool:   "model",
			Model:  "claude-*",
		}},
	}
	ok, err := Evaluate(doc, Action{Tool: "model", Model: "claude-opus"})
	if err != nil {
		t.Fatal(err)
	}
	if ok.Effect != EffectAllow {
		t.Fatalf("claude = %+v", ok)
	}
	no, err := Evaluate(doc, Action{Tool: "model", Model: "gpt-5"})
	if err != nil {
		t.Fatal(err)
	}
	if no.Effect != EffectDeny || no.RuleIndex != -1 {
		t.Fatalf("gpt = %+v", no)
	}
}

func TestEvaluateRejectsInvalidEffect(t *testing.T) {
	_, err := Evaluate(Document{Default: Effect("permit")}, Action{})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestValidateRejectsBrokenGlob(t *testing.T) {
	err := Validate(Document{
		Default: EffectAllow,
		Rules:   []Rule{{Effect: EffectDeny, PathGlob: "["}},
	})
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestEvaluateIgnoresBudgetRules(t *testing.T) {
	doc := Document{
		Default:     EffectAllow,
		BudgetRules: []byte(`{"cap_usd":"10"}`),
		Rules:       []Rule{{Effect: EffectDeny, CommandClass: "secret-read"}},
	}
	got, err := Evaluate(doc, Action{CommandClass: "secret-read"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Effect != EffectDeny {
		t.Fatalf("decision = %+v", got)
	}
}
