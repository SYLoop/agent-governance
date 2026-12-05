package spend

import (
	"context"
	"testing"
)

type recFunc func(context.Context, Event) error

func (f recFunc) Record(ctx context.Context, ev Event) error { return f(ctx, ev) }

func TestUnmeteredEventKeepsAmountEmpty(t *testing.T) {
	var got Event
	var r Recorder = recFunc(func(_ context.Context, ev Event) error {
		got = ev
		return nil
	})
	ev := Event{TenantID: "t", SessionID: "s", Model: "claude-opus", TokensIn: 10, Metered: false}
	if err := r.Record(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if got.Metered || got.AmountUSD != "" {
		t.Fatalf("event = %+v", got)
	}
	if got.TokensIn != 10 {
		t.Fatalf("tokens = %d", got.TokensIn)
	}
}
