package spend_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/spend"
)

func validUsage() spend.UsageEvent {
	return spend.UsageEvent{
		EventID:      "evt-1",
		TenantID:     "tenant-a",
		TeamID:       "team-1",
		UserID:       "user-1",
		EndpointID:   "ep-1",
		HarnessID:    "claude-code",
		Model:        "example-fast",
		SessionID:    "sess-1",
		Repo:         "org/repo",
		InputTokens:  10,
		OutputTokens: 2,
		CacheTokens:  1,
		OccurredAt:   time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC),
		Metering:     spend.MeteringAPIKey,
	}
}

func TestUsageEventValidateAcceptsAPIKeyAndUnmetered(t *testing.T) {
	ev := validUsage()
	if err := ev.Validate(); err != nil {
		t.Fatal(err)
	}
	ev.Metering = spend.MeteringUnmetered
	ev.Repo = ""
	ev.TeamID = ""
	if err := ev.Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestUsageEventValidateRejects(t *testing.T) {
	base := validUsage()
	cases := []struct {
		name   string
		mutate func(e *spend.UsageEvent)
		field  string
	}{
		{name: "event id", field: "event_id", mutate: func(e *spend.UsageEvent) { e.EventID = "  " }},
		{name: "tenant", field: "tenant_id", mutate: func(e *spend.UsageEvent) { e.TenantID = "" }},
		{name: "user", field: "user_id", mutate: func(e *spend.UsageEvent) { e.UserID = "" }},
		{name: "endpoint", field: "endpoint_id", mutate: func(e *spend.UsageEvent) { e.EndpointID = "" }},
		{name: "harness", field: "harness_id", mutate: func(e *spend.UsageEvent) { e.HarnessID = "" }},
		{name: "model", field: "model", mutate: func(e *spend.UsageEvent) { e.Model = "" }},
		{name: "session", field: "session_id", mutate: func(e *spend.UsageEvent) { e.SessionID = "" }},
		{name: "time", field: "occurred_at", mutate: func(e *spend.UsageEvent) { e.OccurredAt = time.Time{} }},
		{name: "metering", field: "metering", mutate: func(e *spend.UsageEvent) { e.Metering = "subscription" }},
		{name: "negative input", field: "input_tokens", mutate: func(e *spend.UsageEvent) { e.InputTokens = -1 }},
		{name: "negative output", field: "output_tokens", mutate: func(e *spend.UsageEvent) { e.OutputTokens = -1 }},
		{name: "negative cache", field: "cache_tokens", mutate: func(e *spend.UsageEvent) { e.CacheTokens = -1 }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev := base
			tc.mutate(&ev)
			err := ev.Validate()
			if err == nil {
				t.Fatal("expected error")
			}
			var ve *spend.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("error type %T, want ValidationError", err)
			}
			if ve.Field != tc.field {
				t.Fatalf("field %q, want %q (%v)", ve.Field, tc.field, err)
			}
		})
	}
}

func TestMeteringAndDecisionConstants(t *testing.T) {
	if spend.MeteringAPIKey != "api_key" || spend.MeteringUnmetered != "unmetered" {
		t.Fatalf("metering constants changed: %q %q", spend.MeteringAPIKey, spend.MeteringUnmetered)
	}
	if spend.DecisionAllow != "allow" || spend.DecisionWarn != "warn" || spend.DecisionHold != "hold" {
		t.Fatalf("decision constants changed: %q %q %q", spend.DecisionAllow, spend.DecisionWarn, spend.DecisionHold)
	}
	reasons := []string{
		spend.ReasonNoBudget,
		spend.ReasonUnderWarn,
		spend.ReasonWarn,
		spend.ReasonHold,
		spend.ReasonOverride,
	}
	seen := map[string]bool{}
	for _, reason := range reasons {
		if reason == "" || seen[reason] {
			t.Fatalf("reason %q is empty or duplicated", reason)
		}
		seen[reason] = true
		if strings.ContainsAny(reason, " \n") {
			t.Fatalf("reason %q is not a single token", reason)
		}
	}
}

func TestDecisionQueryRequiresTenantAndTime(t *testing.T) {
	q := spend.DecisionQuery{
		TenantID: "tenant-a",
		UserID:   "user-1",
		At:       time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC),
	}
	if err := q.Validate(); err != nil {
		t.Fatal(err)
	}
	q.TenantID = ""
	if err := q.Validate(); err == nil {
		t.Fatal("expected tenant error")
	}
	q = spend.DecisionQuery{TenantID: "tenant-a"}
	if err := q.Validate(); err == nil {
		t.Fatal("expected time error")
	}
}
