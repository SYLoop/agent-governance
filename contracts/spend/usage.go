package spend

import (
	"strings"
	"time"
)

// Metering says how a usage event relates to provider cost.
//
// API-key usage is priced from the operator's table. Unmetered usage is a
// subscription seat: tokens are recorded and cost is not treated as dollars.
const (
	MeteringAPIKey    Metering = "api_key"
	MeteringUnmetered Metering = "unmetered"
)

// Metering is the billing class of one usage event.
type Metering string

// UsageEvent is one idempotent usage report from an endpoint.
// EventID is the idempotency key within a tenant. The same id with the same
// payload is a duplicate. The same id with a different payload is a conflict.
type UsageEvent struct {
	EventID      string    `json:"event_id"`
	TenantID     string    `json:"tenant_id"`
	TeamID       string    `json:"team_id,omitempty"`
	UserID       string    `json:"user_id"`
	EndpointID   string    `json:"endpoint_id"`
	HarnessID    string    `json:"harness_id"`
	Model        string    `json:"model"`
	SessionID    string    `json:"session_id"`
	Repo         string    `json:"repo,omitempty"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
	CacheTokens  int64     `json:"cache_tokens"`
	OccurredAt   time.Time `json:"occurred_at"`
	Metering     Metering  `json:"metering"`
}

// ValidationError is a rejected field on a contract value.
type ValidationError struct {
	Field string
	Msg   string
}

func (e *ValidationError) Error() string {
	return e.Field + ": " + e.Msg
}

// Validate checks the fields a caller must supply before accounting.
// Harness ids are checked against the harness contract by the spend service,
// not here, so this package stays free of that dependency.
func (e UsageEvent) Validate() error {
	if err := requiredToken("event_id", e.EventID); err != nil {
		return err
	}
	if err := requiredToken("tenant_id", e.TenantID); err != nil {
		return err
	}
	if err := requiredToken("user_id", e.UserID); err != nil {
		return err
	}
	if err := requiredToken("endpoint_id", e.EndpointID); err != nil {
		return err
	}
	if err := requiredToken("harness_id", e.HarnessID); err != nil {
		return err
	}
	if err := requiredToken("model", e.Model); err != nil {
		return err
	}
	if err := requiredToken("session_id", e.SessionID); err != nil {
		return err
	}
	if strings.TrimSpace(e.TeamID) != e.TeamID || strings.TrimSpace(e.Repo) != e.Repo {
		field := "team_id"
		if strings.TrimSpace(e.Repo) != e.Repo {
			field = "repo"
		}
		return &ValidationError{Field: field, Msg: "must not have surrounding space"}
	}
	if e.OccurredAt.IsZero() {
		return &ValidationError{Field: "occurred_at", Msg: "required"}
	}
	switch e.Metering {
	case MeteringAPIKey, MeteringUnmetered:
	default:
		return &ValidationError{Field: "metering", Msg: "must be api_key or unmetered"}
	}
	if e.InputTokens < 0 {
		return &ValidationError{Field: "input_tokens", Msg: "must be >= 0"}
	}
	if e.OutputTokens < 0 {
		return &ValidationError{Field: "output_tokens", Msg: "must be >= 0"}
	}
	if e.CacheTokens < 0 {
		return &ValidationError{Field: "cache_tokens", Msg: "must be >= 0"}
	}
	return nil
}

func requiredToken(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return &ValidationError{Field: field, Msg: "required"}
	}
	if strings.TrimSpace(value) != value {
		return &ValidationError{Field: field, Msg: "must not have surrounding space"}
	}
	return nil
}

// SamePayload reports whether two events are the same accounting fact.
// Callers compare events after harness ids have been canonicalized.
func (e UsageEvent) SamePayload(other UsageEvent) bool {
	return e.EventID == other.EventID &&
		e.TenantID == other.TenantID &&
		e.TeamID == other.TeamID &&
		e.UserID == other.UserID &&
		e.EndpointID == other.EndpointID &&
		e.HarnessID == other.HarnessID &&
		e.Model == other.Model &&
		e.SessionID == other.SessionID &&
		e.Repo == other.Repo &&
		e.InputTokens == other.InputTokens &&
		e.OutputTokens == other.OutputTokens &&
		e.CacheTokens == other.CacheTokens &&
		e.OccurredAt.Equal(other.OccurredAt) &&
		e.Metering == other.Metering
}
