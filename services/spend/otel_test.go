package spend_test

import (
	"context"
	"testing"

	contract "github.com/yansigit/agent-governance/contracts/spend"
	"github.com/yansigit/agent-governance/observability"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestDecideAndIngestEmitMetrics(t *testing.T) {
	mem := observability.InstallMemory("spend")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })
	svc, _ := newSvc(t)
	when := at()
	d, err := svc.Decide(context.Background(), contract.DecisionQuery{TenantID: "tenant-a", At: when})
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != contract.DecisionAllow {
		t.Fatalf("action %s", d.Action)
	}
	got, err := svc.Ingest(context.Background(), usage("evt-otel", "tenant-a", 1000, when))
	if err != nil {
		t.Fatal(err)
	}
	if !got.Priced {
		t.Fatalf("not priced: %+v", got)
	}
	names := map[string]bool{}
	var usd float64
	rm, err := mem.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			names[m.Name] = true
			if m.Name != "governance.spend.usd" {
				continue
			}
			sum, ok := m.Data.(sdkmetric.Sum[float64])
			if !ok {
				t.Fatalf("usd data %T", m.Data)
			}
			for _, dp := range sum.DataPoints {
				usd += dp.Value
			}
		}
	}
	if !names["governance.spend.decisions"] || !names["governance.spend.usd"] {
		t.Fatalf("metrics %v", names)
	}
	if usd <= 0 {
		t.Fatalf("usd %v", usd)
	}
	foundDecide, foundIngest := false, false
	for _, sp := range mem.Spans.Ended() {
		if sp.Name() == "spend.decide" {
			foundDecide = true
		}
		if sp.Name() == "spend.ingest" {
			foundIngest = true
		}
	}
	if !foundDecide || !foundIngest {
		t.Fatalf("spans decide=%v ingest=%v", foundDecide, foundIngest)
	}
}
