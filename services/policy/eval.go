package policy

import (
	"encoding/json"
	"errors"
	"path"
	"strings"
)

// Validate checks every rule, the default, glob syntax, and budget JSON.
// Evaluate stops at the first match, so a later broken rule would otherwise hide.
func Validate(doc Document) error {
	fallback := doc.Default
	if fallback == "" {
		fallback = EffectDeny
	}
	if err := checkEffect(fallback); err != nil {
		return err
	}
	for _, rule := range doc.Rules {
		if err := checkEffect(rule.Effect); err != nil {
			return err
		}
		if rule.Model != "" {
			if _, err := globMatch(rule.Model, ""); err != nil {
				return err
			}
		}
		if rule.PathGlob != "" {
			if _, err := globMatch(rule.PathGlob, ""); err != nil {
				return err
			}
		}
	}
	if len(doc.BudgetRules) > 0 && !json.Valid(doc.BudgetRules) {
		return ErrInvalid
	}
	if err := validateMCP(doc.MCP); err != nil {
		return err
	}
	if err := validateModels(doc.Models); err != nil {
		return err
	}
	return nil
}

// Effect is the decision a rule produces. Empty means unset.
type Effect string

const (
	EffectAllow Effect = "allow"
	EffectDeny  Effect = "deny"
	EffectHold  Effect = "hold"
)

// ErrInvalid means a document or a glob cannot be evaluated.
var ErrInvalid = errors.New("policy: invalid")

// Rule matches an action when every set constraint matches.
// Command class and tool are exact. Model and path use globs; ** crosses
// path segments.
type Rule struct {
	Effect       Effect `json:"effect"`
	CommandClass string `json:"command_class,omitempty"`
	Tool         string `json:"tool,omitempty"`
	Model        string `json:"model,omitempty"`
	PathGlob     string `json:"path_glob,omitempty"`
}

// Document is one immutable policy version.
// BudgetRules is stored for the spend component and is not evaluated here.
// MCP and Models are optional. Tool-call Evaluate ignores them. EvaluateMCP
// and EvaluateModels read them. Absent sections are not configured, which is
// a different result from an allow.
type Document struct {
	Rules       []Rule        `json:"rules"`
	Default     Effect        `json:"default,omitempty"`
	BudgetRules []byte        `json:"-"`
	MCP         *MCPAllowlist `json:"mcp,omitempty"`
	Models      *ModelPolicy  `json:"models,omitempty"`
}

// Action is the proposed tool call an enforcement component asks about.
type Action struct {
	CommandClass string `json:"command_class,omitempty"`
	Tool         string `json:"tool,omitempty"`
	Model        string `json:"model,omitempty"`
	Path         string `json:"path,omitempty"`
	Harness      string `json:"harness,omitempty"`
}

// Decision is the result of Evaluate.
// RuleIndex is -1 when Default applied.
type Decision struct {
	Effect    Effect `json:"effect"`
	RuleIndex int    `json:"rule_index"`
}

// Evaluate applies doc to action. The first matching rule wins.
// An empty default denies, so a policy that forgets a default fails closed.
func Evaluate(doc Document, action Action) (Decision, error) {
	fallback := doc.Default
	if fallback == "" {
		fallback = EffectDeny
	}
	if err := checkEffect(fallback); err != nil {
		return Decision{}, err
	}
	for i, rule := range doc.Rules {
		if err := checkEffect(rule.Effect); err != nil {
			return Decision{}, err
		}
		ok, err := rule.match(action)
		if err != nil {
			return Decision{}, err
		}
		if ok {
			return Decision{Effect: rule.Effect, RuleIndex: i}, nil
		}
	}
	return Decision{Effect: fallback, RuleIndex: -1}, nil
}

func checkEffect(effect Effect) error {
	switch effect {
	case EffectAllow, EffectDeny, EffectHold:
		return nil
	default:
		return ErrInvalid
	}
}

func (r Rule) match(action Action) (bool, error) {
	if r.CommandClass != "" && r.CommandClass != action.CommandClass {
		return false, nil
	}
	if r.Tool != "" && r.Tool != action.Tool {
		return false, nil
	}
	if r.Model != "" {
		ok, err := globMatch(r.Model, action.Model)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	if r.PathGlob != "" {
		ok, err := globMatch(r.PathGlob, action.Path)
		if err != nil {
			return false, err
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

func globMatch(pattern, value string) (bool, error) {
	if strings.Contains(pattern, "**") {
		return matchParts(strings.Split(pattern, "/"), strings.Split(value, "/")), nil
	}
	ok, err := path.Match(pattern, value)
	if err != nil {
		return false, ErrInvalid
	}
	return ok, nil
}

func matchParts(pat, val []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			if matchParts(pat[1:], val) {
				return true
			}
			if len(val) == 0 {
				return false
			}
			val = val[1:]
			continue
		}
		if len(val) == 0 {
			return false
		}
		ok, err := path.Match(pat[0], val[0])
		if err != nil || !ok {
			return false
		}
		pat = pat[1:]
		val = val[1:]
	}
	return len(val) == 0
}

// documentJSON is the on-the-wire policy document.
// BudgetRules stays raw JSON so a spend rule object is not base64.
type documentJSON struct {
	Rules       []Rule          `json:"rules"`
	Default     Effect          `json:"default,omitempty"`
	BudgetRules json.RawMessage `json:"budget_rules,omitempty"`
	MCP         *MCPAllowlist   `json:"mcp,omitempty"`
	Models      *ModelPolicy    `json:"models,omitempty"`
}

// MarshalJSON embeds budget_rules as JSON.
func (d Document) MarshalJSON() ([]byte, error) {
	body := documentJSON{Rules: d.Rules, Default: d.Default, MCP: d.MCP, Models: d.Models}
	if len(d.BudgetRules) > 0 {
		body.BudgetRules = json.RawMessage(d.BudgetRules)
	}
	return json.Marshal(body)
}

// UnmarshalJSON accepts a budget_rules object or array.
func (d *Document) UnmarshalJSON(b []byte) error {
	var body documentJSON
	if err := json.Unmarshal(b, &body); err != nil {
		return err
	}
	d.Rules = body.Rules
	d.Default = body.Default
	d.BudgetRules = append([]byte(nil), body.BudgetRules...)
	d.MCP = body.MCP
	d.Models = body.Models
	return nil
}
