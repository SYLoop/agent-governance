package observability

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestInstallWithoutCollectorStillPropagates(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_SDK_DISABLED", "")
	t.Setenv("OTEL_SERVICE_NAME", "")
	shutdown, err := Install(context.Background(), "api")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = shutdown(context.Background())
		_ = InstallMemory("reset").Shutdown(context.Background())
	})
	ctx, span := Start(context.Background(), "api POST /v1/kills")
	defer span.End()
	tp := TraceParent(ctx)
	if !strings.HasPrefix(tp, "00-") || strings.Contains(tp, "00000000000000000000000000000000") {
		t.Fatalf("traceparent %q", tp)
	}
	child := ContextFromTraceParent(context.Background(), tp)
	_, childSpan := Start(child, "endpoint.kill.apply")
	childSpan.End()
	if traceID(TraceParent(child)) != traceID(tp) {
		t.Fatalf("child did not stay on %s", tp)
	}
}

func TestOverhead(t *testing.T) {
	const n = 4000
	_ = InstallMemory("reset").Shutdown(context.Background())
	noop := timeCall(n, func() {
		ctx, span := Start(context.Background(), "policy.evaluate")
		span.End()
		RecordPolicyLatency(ctx, 20*time.Microsecond, "allow")
		RecordEnforcement(ctx, "allow")
	})
	mem := InstallMemory("overhead")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })
	sdk := timeCall(n, func() {
		ctx, span := Start(context.Background(), "policy.evaluate")
		span.SetAttributes()
		span.End()
		RecordPolicyLatency(ctx, 20*time.Microsecond, "allow")
		RecordEnforcement(ctx, "allow")
	})
	overhead := sdk - noop
	if overhead < 0 {
		overhead = 0
	}
	t.Logf("otel_overhead n=%d noop_ns=%d sdk_ns=%d overhead_ns=%d", n, noop, sdk, overhead)
}

func timeCall(n int, fn func()) int64 {
	start := time.Now()
	for i := 0; i < n; i++ {
		fn()
	}
	return time.Since(start).Nanoseconds() / int64(n)
}
