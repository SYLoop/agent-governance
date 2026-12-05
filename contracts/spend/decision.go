package spend

import "time"

// Decision actions enforcement can act on.
//
// Allow is under the warning line. Warn is at or above the warning line and
// under the cap; it does not block. Hold means new agent actions wait for an
// approval override.
const (
	DecisionAllow DecisionAction = "allow"
	DecisionWarn  DecisionAction = "warn"
	DecisionHold  DecisionAction = "hold"
)

// Reasons are stable tokens on a decision. They are not display copy.
const (
	ReasonNoBudget  = "no_budget"
	ReasonUnderWarn = "under_warn"
	ReasonWarn      = "warn_threshold"
	ReasonHold      = "cap_reached"
	ReasonOverride  = "override"
)

// DecisionAction is allow, warn, or hold.
type DecisionAction string

// DecisionQuery is the enforcement check for one action that has not run yet.
// Only budgets whose scope matches the fields set here are considered.
// A tenant budget matches every query for that tenant.
type DecisionQuery struct {
	TenantID   string    `json:"tenant_id"`
	TeamID     string    `json:"team_id,omitempty"`
	UserID     string    `json:"user_id,omitempty"`
	EndpointID string    `json:"endpoint_id,omitempty"`
	HarnessID  string    `json:"harness_id,omitempty"`
	Model      string    `json:"model,omitempty"`
	Repo       string    `json:"repo,omitempty"`
	SessionID  string    `json:"session_id,omitempty"`
	At         time.Time `json:"at"`
}

// Validate checks the fields Decide requires. Empty optional dimensions mean
// those scopes are not part of this check.
func (q DecisionQuery) Validate() error {
	if err := requiredToken("tenant_id", q.TenantID); err != nil {
		return err
	}
	if q.At.IsZero() {
		return &ValidationError{Field: "at", Msg: "required"}
	}
	return nil
}

// BudgetStatus is one matching budget at the decision time.
type BudgetStatus struct {
	BudgetID    string         `json:"budget_id"`
	Scope       string         `json:"scope"`
	ScopeID     string         `json:"scope_id,omitempty"`
	Period      string         `json:"period"`
	PeriodStart time.Time      `json:"period_start"`
	PeriodEnd   time.Time      `json:"period_end"`
	SpendUSD    string         `json:"spend_usd"`
	CapUSD      string         `json:"cap_usd"`
	Ratio       string         `json:"ratio"`
	Action      DecisionAction `json:"action"`
	HoldID      string         `json:"hold_id,omitempty"`
	Overridden  bool           `json:"overridden"`
	OverrideID  string         `json:"override_id,omitempty"`
}

// Decision is the enforcement answer. Action is the most restrictive matching
// budget. Hold outranks warn, and warn outranks allow. An override lifts a
// hold for that budget's current period only.
type Decision struct {
	Action  DecisionAction `json:"action"`
	Reason  string         `json:"reason"`
	Budgets []BudgetStatus `json:"budgets"`
	At      time.Time      `json:"at"`
}
