package observability

import (
	"context"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestMetricsAreRecorded(t *testing.T) {
	mem := InstallMemory("metrics")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })
	ctx := context.Background()
	RecordPolicyLatency(ctx, 25*time.Millisecond, "deny")
	RecordEnforcement(ctx, "allow")
	RecordEnforcement(ctx, "deny")
	RecordSpendUSD(ctx, 1.25)
	RecordSpendDecision(ctx, "hold")
	RecordKillPropagation(ctx, 0.4)
	RecordKillEvent(ctx, "engage")
	RecordPolicyLatency(ctx, time.Millisecond, "PROMPT-BODY-DO-NOT-EXPORT")

	rm, err := mem.Collect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]struct{}{}
	var decisions []string
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			names[m.Name] = struct{}{}
			if m.Name != metricPolicyLatency {
				continue
			}
			h, ok := m.Data.(metricdata.Histogram[float64])
			if !ok {
				t.Fatalf("latency data %T", m.Data)
			}
			for _, dp := range h.DataPoints {
				for _, a := range dp.Attributes.ToSlice() {
					if string(a.Key) == "decision" {
						decisions = append(decisions, a.Value.AsString())
					}
				}
			}
		}
	}
	for _, name := range []string{
		metricPolicyLatency, metricEnforcement, metricSpendUSD,
		metricSpendDecision, metricKillProp, metricKillEvents,
	} {
		if _, ok := names[name]; !ok {
			t.Fatalf("missing metric %s in %v", name, names)
		}
	}
	joined := strings.Join(decisions, ",")
	if !strings.Contains(joined, "deny") || !strings.Contains(joined, "other") {
		t.Fatalf("decisions %v", decisions)
	}
	if strings.Contains(joined, "PROMPT") {
		t.Fatalf("label kept payload %v", decisions)
	}
}
