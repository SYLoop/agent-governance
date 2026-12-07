package observability

import (
	"context"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	lognoop "go.opentelemetry.io/otel/log/noop"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

// Memory is an in-process exporter for tests.
type Memory struct {
	Spans  *tracetest.SpanRecorder
	Reader *sdkmetric.ManualReader
	logs   *logBox

	tp *sdktrace.TracerProvider
	mp *sdkmetric.MeterProvider
	lp *sdklog.LoggerProvider
}

type logBox struct {
	mu     sync.Mutex
	bodies []string
	attrs  []string
}

func (b *logBox) Enabled(context.Context, sdklog.EnabledParameters) bool { return true }

func (b *logBox) OnEmit(_ context.Context, rec *sdklog.Record) error {
	if rec == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if rec.Body().Type() == attribute.STRING {
		b.bodies = append(b.bodies, rec.Body().AsString())
	}
	rec.WalkAttributes(func(kv attribute.KeyValue) bool {
		b.attrs = append(b.attrs, string(kv.Key)+"="+kv.Value.String())
		return true
	})
	return nil
}

func (b *logBox) Shutdown(context.Context) error { return nil }

func (b *logBox) ForceFlush(context.Context) error { return nil }

// Bodies returns log bodies seen so far.
func (m *Memory) Bodies() []string {
	if m == nil || m.logs == nil {
		return nil
	}
	m.logs.mu.Lock()
	defer m.logs.mu.Unlock()
	out := make([]string, len(m.logs.bodies))
	copy(out, m.logs.bodies)
	return out
}

// LogAttrs returns key=value lines from log records.
func (m *Memory) LogAttrs() []string {
	if m == nil || m.logs == nil {
		return nil
	}
	m.logs.mu.Lock()
	defer m.logs.mu.Unlock()
	out := make([]string, len(m.logs.attrs))
	copy(out, m.logs.attrs)
	return out
}

// Collect reads the in-memory metrics.
func (m *Memory) Collect(ctx context.Context) (metricdata.ResourceMetrics, error) {
	var rm metricdata.ResourceMetrics
	if m == nil || m.Reader == nil {
		return rm, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	err := m.Reader.Collect(ctx, &rm)
	return rm, err
}

// InstallMemory points the global providers at in-memory exporters.
// Shutdown restores the noop providers.
func InstallMemory(service string) *Memory {
	if service == "" {
		service = "test"
	}
	rec := tracetest.NewSpanRecorder()
	reader := sdkmetric.NewManualReader()
	box := &logBox{}
	res := resource.NewSchemaless(attribute.String("service.name", service))
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.AlwaysSample()),
		sdktrace.WithSpanProcessor(rec),
	)
	mp := sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(reader),
	)
	lp := sdklog.NewLoggerProvider(
		sdklog.WithResource(res),
		sdklog.WithProcessor(redactLogs{}),
		sdklog.WithProcessor(box),
	)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	otel.SetLoggerProvider(lp)
	setLogger(lp, service)
	rebind()
	return &Memory{Spans: rec, Reader: reader, logs: box, tp: tp, mp: mp, lp: lp}
}

// Shutdown flushes exporters and restores noop providers.
func (m *Memory) Shutdown(ctx context.Context) error {
	if m == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	var err error
	if m.lp != nil {
		err = m.lp.Shutdown(ctx)
	}
	if m.mp != nil {
		if e := m.mp.Shutdown(ctx); err == nil {
			err = e
		}
	}
	if m.tp != nil {
		if e := m.tp.Shutdown(ctx); err == nil {
			err = e
		}
	}
	otel.SetTracerProvider(tracenoop.NewTracerProvider())
	otel.SetMeterProvider(metricnoop.NewMeterProvider())
	otel.SetLoggerProvider(lognoop.NewLoggerProvider())
	logMu.Lock()
	base = nil
	logMu.Unlock()
	rebind()
	return err
}
