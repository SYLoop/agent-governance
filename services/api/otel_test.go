package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/observability"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestStampKillReachesControlView(t *testing.T) {
	mem := observability.InstallMemory("api")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })
	s := NewServer(nil, nil)
	ctx, span := observability.Start(context.Background(), "api POST /v1/kills")
	defer span.End()
	cmd := control.Command{ID: "cmd-1", Scope: control.ScopeTenant}
	s.stampKill(ctx, &cmd)
	if cmd.TraceParent == "" {
		t.Fatal("traceparent was not stamped")
	}
	view := control.View{Commands: []control.Command{{ID: "cmd-1", Scope: control.ScopeTenant}}}
	s.attachTraces(&view)
	if view.Commands[0].TraceParent != cmd.TraceParent {
		t.Fatalf("view traceparent %q", view.Commands[0].TraceParent)
	}
}

func TestAPISpanAndKillMetric(t *testing.T) {
	mem := observability.InstallMemory("api")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })
	s := NewServer(nil, nil)
	srv := httptest.NewServer(s.Handler())
	t.Cleanup(srv.Close)
	res, err := http.Get(srv.URL + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("status %d", res.StatusCode)
	}
	found := false
	for _, sp := range mem.Spans.Ended() {
		if strings.Contains(sp.Name(), "GET /healthz") {
			found = true
		}
		for _, a := range sp.Attributes() {
			if strings.Contains(a.Value.String(), "Bearer") {
				t.Fatalf("header leaked into %s", sp.Name())
			}
		}
	}
	if !found {
		t.Fatal("health span missing")
	}
	observability.RecordKillEvent(context.Background(), "engage")
	rm, err := mem.Collect(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !hasMetric(rm, "governance.killswitch.events") {
		t.Fatal("kill metric missing")
	}
}

func hasMetric(rm sdkmetric.ResourceMetrics, name string) bool {
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if m.Name == name {
				return true
			}
		}
	}
	return false
}
