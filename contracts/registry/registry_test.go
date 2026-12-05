package registry

import (
	"context"
	"testing"
	"time"
)

type sinkFunc func(context.Context, string, string, string, []HarnessInput, time.Time) ([]HarnessInstance, error)

func (f sinkFunc) ReportHarnesses(ctx context.Context, tenantID, actor, endpointID string, found []HarnessInput, at time.Time) ([]HarnessInstance, error) {
	return f(ctx, tenantID, actor, endpointID, found, at)
}

func TestInventorySinkAcceptsCanonicalFamily(t *testing.T) {
	var got []HarnessInput
	var sink InventorySink = sinkFunc(func(_ context.Context, _, _, _ string, found []HarnessInput, _ time.Time) ([]HarnessInstance, error) {
		got = found
		return []HarnessInstance{{Family: "grok"}}, nil
	})
	out, err := sink.ReportHarnesses(context.Background(), "t", "ada", "e", []HarnessInput{{
		Family: "cursor", Version: "1", ConfigHash: "abc",
	}}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Family != "cursor" {
		t.Fatalf("reported = %+v", got)
	}
	if out[0].Family != "grok" {
		t.Fatalf("stored family = %s", out[0].Family)
	}
}
