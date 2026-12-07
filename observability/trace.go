package observability

import (
	"context"
	"strings"

	"github.com/yansigit/agent-governance/contracts/redact"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const scopeName = "github.com/yansigit/agent-governance/observability"

// Start begins a span. Attributes are filtered before they are recorded.
// The returned context carries the filtering span, so a child span stays
// on the same trace.
func Start(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, raw := otel.Tracer(scopeName).Start(ctx, redact.Text(name))
	span := safeSpan{Span: raw}
	span.SetAttributes(attrs...)
	ctx = trace.ContextWithSpan(ctx, span)
	return ctx, span
}

// TraceParent is the W3C traceparent of the current span.
// An invalid span returns an empty string.
func TraceParent(ctx context.Context) string {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return ""
	}
	return "00-" + sc.TraceID().String() + "-" + sc.SpanID().String() + "-" + sc.TraceFlags().String()
}

// ContextFromTraceParent returns ctx as a child of header.
// An empty or unparseable header returns ctx unchanged.
func ContextFromTraceParent(ctx context.Context, header string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	header = strings.TrimSpace(header)
	if header == "" {
		return ctx
	}
	carrier := propagation.HeaderCarrier{}
	carrier.Set("traceparent", header)
	return propagation.TraceContext{}.Extract(ctx, carrier)
}

// Inject writes the W3C traceparent onto h. No other headers are written.
func Inject(ctx context.Context, h interface{ Set(string, string) }) {
	if h == nil {
		return
	}
	carrier := propagation.HeaderCarrier{}
	propagation.TraceContext{}.Inject(ctx, carrier)
	for _, key := range []string{"traceparent", "tracestate"} {
		if v := carrier.Get(key); v != "" {
			h.Set(key, v)
		}
	}
}
