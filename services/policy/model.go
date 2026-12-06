package policy

import (
	"fmt"
	"strings"

	"github.com/yansigit/agent-governance/contracts/harness"
)

const (
	// ReasonDeny is a model rule whose effect is deny.
	ReasonDeny = "deny"
	// ReasonDefault is the model policy default. An empty default denies.
	ReasonDefault = "default"
)

// ModelPolicy is the light model allow/deny list for one policy version.
// Rules are first-match, same as tool-call rules. The default applies when
// nothing matches. Empty default denies. Assignment to a tenant, team, user,
// or endpoint is how the list becomes per tenant or per group.
type ModelPolicy struct {
	Default Effect      `json:"default,omitempty"`
	Rules   []ModelRule `json:"rules,omitempty"`
}

// ModelRule matches a harness, a model id glob, and a provider. Empty harness
// matches every harness. "*" and "**" do too. Any other harness is an exact
// family id, and the cursor alias matches grok. Provider is compared
// case-insensitively. Model globs use the same * and ** rules as paths.
type ModelRule struct {
	Harness  string `json:"harness,omitempty"`
	Model    string `json:"model,omitempty"`
	Provider string `json:"provider,omitempty"`
	Effect   Effect `json:"effect"`
}

// ModelUsage is one model observation from session usage. Inventory reports
// do not carry the model id; the caller supplies the model the harness used.
type ModelUsage struct {
	Harness  string `json:"harness,omitempty"`
	Model    string `json:"model,omitempty"`
	Provider string `json:"provider,omitempty"`
}

// ModelDecision is one usage's result. Effect is allow, deny, or unset.
// Provider is the provider the rule was compared with: the usage provider
// when set, otherwise a provider derived from the model id.
type ModelDecision struct {
	Effect    string `json:"effect"`
	Reason    string `json:"reason"`
	RuleIndex int    `json:"rule_index"`
	Harness   string `json:"harness,omitempty"`
	Model     string `json:"model,omitempty"`
	Provider  string `json:"provider,omitempty"`
}

// ModelEvaluation is the batch EvaluateModels returns.
type ModelEvaluation struct {
	Configured bool            `json:"configured"`
	Decisions  []ModelDecision `json:"decisions"`
}

// EvaluateModels decides each usage. A nil models section yields unset, not
// allow. Provider derivation is a prefix heuristic and is empty for model ids
// this package does not recognize.
func EvaluateModels(doc Document, usages []ModelUsage) (ModelEvaluation, error) {
	if doc.Models == nil {
		decisions := make([]ModelDecision, 0, len(usages))
		for _, usage := range usages {
			decisions = append(decisions, ModelDecision{
				Effect:    DecisionUnset,
				Reason:    ReasonNotConfigured,
				RuleIndex: -1,
				Harness:   usage.Harness,
				Model:     usage.Model,
				Provider:  deriveProvider(usage.Model, usage.Provider),
			})
		}
		return ModelEvaluation{Configured: false, Decisions: decisions}, nil
	}
	if err := validateModels(doc.Models); err != nil {
		return ModelEvaluation{}, err
	}
	fallback := doc.Models.Default
	if fallback == "" {
		fallback = EffectDeny
	}
	decisions := make([]ModelDecision, 0, len(usages))
	for _, usage := range usages {
		decision, err := decideModel(*doc.Models, fallback, usage)
		if err != nil {
			return ModelEvaluation{}, err
		}
		decisions = append(decisions, decision)
	}
	return ModelEvaluation{Configured: true, Decisions: decisions}, nil
}

func validateModels(list *ModelPolicy) error {
	if list == nil {
		return nil
	}
	fallback := list.Default
	if fallback == "" {
		fallback = EffectDeny
	}
	if fallback != EffectAllow && fallback != EffectDeny {
		return fmt.Errorf("%w: model default", ErrInvalid)
	}
	for _, rule := range list.Rules {
		if rule.Effect != EffectAllow && rule.Effect != EffectDeny {
			return fmt.Errorf("%w: model effect", ErrInvalid)
		}
		if err := validHarness(rule.Harness); err != nil {
			return err
		}
		if rule.Model != "" {
			if _, err := globMatch(rule.Model, "x"); err != nil {
				return err
			}
		}
		if strings.ContainsAny(rule.Provider, " \t\r\n") {
			return fmt.Errorf("%w: provider", ErrInvalid)
		}
	}
	return nil
}

func validHarness(name string) error {
	if name == "" || name == "*" || name == "**" {
		return nil
	}
	if strings.ContainsAny(name, "*?[]") || len(name) > 64 {
		return fmt.Errorf("%w: harness", ErrInvalid)
	}
	return nil
}

func decideModel(list ModelPolicy, fallback Effect, usage ModelUsage) (ModelDecision, error) {
	decision := ModelDecision{
		Harness:  usage.Harness,
		Model:    usage.Model,
		Provider: deriveProvider(usage.Model, usage.Provider),
	}
	for i, rule := range list.Rules {
		ok, err := rule.match(usage, decision.Provider)
		if err != nil {
			return ModelDecision{}, err
		}
		if !ok {
			continue
		}
		decision.Effect = string(rule.Effect)
		decision.RuleIndex = i
		if rule.Effect == EffectAllow {
			decision.Reason = ReasonAllow
		} else {
			decision.Reason = ReasonDeny
		}
		return decision, nil
	}
	decision.Effect = string(fallback)
	decision.Reason = ReasonDefault
	decision.RuleIndex = -1
	return decision, nil
}

func (r ModelRule) match(usage ModelUsage, provider string) (bool, error) {
	if !harnessMatch(r.Harness, usage.Harness) {
		return false, nil
	}
	if r.Provider != "" && !strings.EqualFold(strings.TrimSpace(r.Provider), provider) {
		return false, nil
	}
	if r.Model == "" {
		return true, nil
	}
	if usage.Model == "" {
		return false, nil
	}
	return globMatch(r.Model, usage.Model)
}

func harnessMatch(ruleHarness, usageHarness string) bool {
	if ruleHarness == "" || ruleHarness == "*" || ruleHarness == "**" {
		return true
	}
	if ruleHarness == usageHarness {
		return true
	}
	rule, ruleOK := harness.Lookup(ruleHarness)
	usage, usageOK := harness.Lookup(usageHarness)
	return ruleOK && usageOK && rule.ID == usage.ID
}

// deriveProvider prefers an explicit provider. Otherwise the segment before
// the first slash is the provider. Known prefixes cover the model ids the
// harnesses report without a provider segment. Anything else stays empty,
// and a provider rule does not match it.
func deriveProvider(model, explicit string) string {
	if provider := strings.ToLower(strings.TrimSpace(explicit)); provider != "" {
		return provider
	}
	model = strings.TrimSpace(model)
	if i := strings.Index(model, "/"); i > 0 {
		return strings.ToLower(model[:i])
	}
	lower := strings.ToLower(model)
	switch {
	case strings.HasPrefix(lower, "claude"):
		return "anthropic"
	case strings.HasPrefix(lower, "gpt"), strings.HasPrefix(lower, "chatgpt"), strings.HasPrefix(lower, "o1"), strings.HasPrefix(lower, "o3"), strings.HasPrefix(lower, "o4"):
		return "openai"
	case strings.HasPrefix(lower, "gemini"):
		return "google"
	case strings.HasPrefix(lower, "grok"):
		return "xai"
	default:
		return ""
	}
}
