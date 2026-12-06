package spend

import "context"

// Event is one session's usage as reported by an endpoint.
// AmountUSD is a decimal string. When Metered is false the provider did
// not price the session; AmountUSD is empty and must be labelled as such.
type Event struct {
	TenantID          string `json:"tenant_id"`
	UserID            string `json:"user_id,omitempty"`
	EndpointID        string `json:"endpoint_id,omitempty"`
	HarnessInstanceID string `json:"harness_instance_id,omitempty"`
	SessionID         string `json:"session_id,omitempty"`
	Repo              string `json:"repo,omitempty"`
	Model             string `json:"model,omitempty"`
	TokensIn          int64  `json:"tokens_in,omitempty"`
	TokensOut         int64  `json:"tokens_out,omitempty"`
	CacheTokens       int64  `json:"cache_tokens,omitempty"`
	AmountUSD         string `json:"amount_usd,omitempty"`
	Metered           bool   `json:"metered"`
	AtUnixNano        int64  `json:"at_unix_nano"`
}

// Recorder accepts usage events. The spend component implements it.
type Recorder interface {
	Record(ctx context.Context, ev Event) error
}

// State is the cap position for one scope. warn is 80% in the product
// design; WarnPct is stored with the budget, not assumed here.
type State string

const (
	StateOK   State = "ok"
	StateWarn State = "warn"
	StateHold State = "hold"
)

// Status is a point-in-time cap reading. This package does not compute it.
type Status struct {
	Scope    string `json:"scope"`
	ScopeID  string `json:"scope_id"`
	Period   string `json:"period"`
	CapUSD   string `json:"cap_usd"`
	SpentUSD string `json:"spent_usd"`
	WarnPct  int    `json:"warn_pct"`
	State    State  `json:"state"`
	Metered  bool   `json:"metered"`
}

// Reader returns cap status. The spend component implements it.
type Reader interface {
	Status(ctx context.Context, tenantID, scope, scopeID, period string) (Status, error)
}
