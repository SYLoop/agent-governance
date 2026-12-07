package observability

import (
	"context"
	"net/url"
	"os"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploggrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Install configures the global providers for service.
// OTEL_SDK_DISABLED=true leaves the noop providers in place.
// OTEL_EXPORTER_OTLP_ENDPOINT exports traces, metrics, and logs.
// Without an endpoint the SDK still assigns trace ids and drops the data
// in-process, which is what keeps traceparent propagation working.
func Install(ctx context.Context, service string) (func(context.Context) error, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	service = serviceName(service)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	if disabled() {
		rebind()
		return func(context.Context) error { return nil }, nil
	}
	endpoint, insecure, ok := otlpEndpoint()
	res := resource.NewSchemaless(attribute.String("service.name", service))
	var (
		tp *sdktrace.TracerProvider
		mp *sdkmetric.MeterProvider
		lp *sdklog.LoggerProvider
	)
	if ok {
		traceExp, err := otlptracegrpc.New(ctx, endpointOpts(endpoint, insecure)...)
		if err != nil {
			return nil, err
		}
		metricExp, err := otlpmetricgrpc.New(ctx,
			append(metricEndpointOpts(endpoint, insecure),
				otlpmetricgrpc.WithTemporalitySelector(func(sdkmetric.InstrumentKind) metricdata.Temporality {
					return metricdata.CumulativeTemporality
				}),
			)...,
		)
		if err != nil {
			return nil, err
		}
		logExp, err := otlploggrpc.New(ctx, logEndpointOpts(endpoint, insecure)...)
		if err != nil {
			return nil, err
		}
		tp = sdktrace.NewTracerProvider(
			sdktrace.WithResource(res),
			sdktrace.WithSampler(sdktrace.AlwaysSample()),
			sdktrace.WithBatcher(traceExp),
		)
		mp = sdkmetric.NewMeterProvider(
			sdkmetric.WithResource(res),
			sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp)),
		)
		lp = sdklog.NewLoggerProvider(
			sdklog.WithResource(res),
			sdklog.WithProcessor(redactLogs{}),
			sdklog.WithProcessor(sdklog.NewBatchProcessor(logExp)),
		)
	} else {
		tp = sdktrace.NewTracerProvider(
			sdktrace.WithResource(res),
			sdktrace.WithSampler(sdktrace.AlwaysSample()),
			sdktrace.WithBatcher(discardSpans{}),
		)
		mp = sdkmetric.NewMeterProvider(sdkmetric.WithResource(res))
		lp = sdklog.NewLoggerProvider(
			sdklog.WithResource(res),
			sdklog.WithProcessor(redactLogs{}),
		)
	}
	otel.SetTracerProvider(tp)
	otel.SetMeterProvider(mp)
	otel.SetLoggerProvider(lp)
	setLogger(lp, service)
	rebind()
	return func(ctx context.Context) error {
		if ctx == nil {
			ctx = context.Background()
		}
		err1 := lp.Shutdown(ctx)
		err2 := mp.Shutdown(ctx)
		err3 := tp.Shutdown(ctx)
		if err1 != nil {
			return err1
		}
		if err2 != nil {
			return err2
		}
		return err3
	}, nil
}

func serviceName(service string) string {
	if v := strings.TrimSpace(os.Getenv("OTEL_SERVICE_NAME")); v != "" {
		return v
	}
	service = strings.TrimSpace(service)
	if service == "" {
		return "agent-governance"
	}
	return service
}

func disabled() bool {
	v := strings.ToLower(strings.TrimSpace(os.Getenv("OTEL_SDK_DISABLED")))
	return v == "true" || v == "1" || v == "yes"
}

func otlpEndpoint() (host string, insecure bool, ok bool) {
	raw := strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))
	if raw == "" {
		return "", false, false
	}
	insecure = true
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || u.Host == "" {
			return "", false, false
		}
		if u.Scheme == "https" {
			insecure = false
		}
		return u.Host, insecure, true
	}
	return raw, true, true
}

func endpointOpts(host string, insecure bool) []otlptracegrpc.Option {
	opts := []otlptracegrpc.Option{otlptracegrpc.WithEndpoint(host)}
	if insecure {
		opts = append(opts, otlptracegrpc.WithInsecure())
	}
	return opts
}

func metricEndpointOpts(host string, insecure bool) []otlpmetricgrpc.Option {
	opts := []otlpmetricgrpc.Option{otlpmetricgrpc.WithEndpoint(host)}
	if insecure {
		opts = append(opts, otlpmetricgrpc.WithInsecure())
	}
	return opts
}

func logEndpointOpts(host string, insecure bool) []otlploggrpc.Option {
	opts := []otlploggrpc.Option{otlploggrpc.WithEndpoint(host)}
	if insecure {
		opts = append(opts, otlploggrpc.WithInsecure())
	}
	return opts
}

type discardSpans struct{}

func (discardSpans) ExportSpans(context.Context, []sdktrace.ReadOnlySpan) error { return nil }

func (discardSpans) Shutdown(context.Context) error { return nil }
