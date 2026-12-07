package observability

import (
	"context"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const (
	metricPolicyLatency = "governance.policy.decision.latency"
	metricEnforcement   = "governance.enforcement.decisions"
	metricSpendUSD      = "governance.spend.usd"
	metricSpendDecision = "governance.spend.decisions"
	metricKillProp      = "governance.killswitch.propagation"
	metricKillEvents    = "governance.killswitch.events"
)

type instruments struct {
	policy      metric.Float64Histogram
	enforcement metric.Int64Counter
	spendUSD    metric.Float64Counter
	spendDecide metric.Int64Counter
	killProp    metric.Float64Histogram
	killEvents  metric.Int64Counter
}

var (
	instMu sync.RWMutex
	inst   *instruments
)

func rebind() {
	instMu.Lock()
	inst = newInstruments(otel.Meter(scopeName))
	instMu.Unlock()
}

func current() *instruments {
	instMu.RLock()
	defer instMu.RUnlock()
	return inst
}

func newInstruments(m metric.Meter) *instruments {
	bounds := metric.WithExplicitBucketBoundaries(
		0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30,
	)
	out := &instruments{}
	if h, err := m.Float64Histogram(metricPolicyLatency,
		metric.WithUnit("s"),
		metric.WithDescription("Seconds to evaluate one policy document."),
		bounds,
	); err == nil {
		out.policy = h
	}
	if c, err := m.Int64Counter(metricEnforcement,
		metric.WithDescription("Enforcement decisions by result."),
	); err == nil {
		out.enforcement = c
	}
	if c, err := m.Float64Counter(metricSpendUSD,
		metric.WithUnit("usd"),
		metric.WithDescription("Priced usage recorded by the spend handler."),
	); err == nil {
		out.spendUSD = c
	}
	if c, err := m.Int64Counter(metricSpendDecision,
		metric.WithDescription("Spend decisions by action."),
	); err == nil {
		out.spendDecide = c
	}
	if h, err := m.Float64Histogram(metricKillProp,
		metric.WithUnit("s"),
		metric.WithDescription("Seconds from a kill-switch engage to the endpoint ack."),
		bounds,
	); err == nil {
		out.killProp = h
	}
	if c, err := m.Int64Counter(metricKillEvents,
		metric.WithDescription("Kill-switch events by phase."),
	); err == nil {
		out.killEvents = c
	}
	return out
}

func oneOf(value string, allowed ...string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	for _, a := range allowed {
		if value == a {
			return value
		}
	}
	return "other"
}

// RecordPolicyLatency records one policy evaluation.
// effect is limited to allow, deny, hold, or error.
func RecordPolicyLatency(ctx context.Context, d time.Duration, effect string) {
	in := current()
	if in == nil || in.policy == nil || d < 0 {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	in.policy.Record(ctx, d.Seconds(), metric.WithAttributes(
		attribute.String("decision", oneOf(effect, "allow", "deny", "hold", "error")),
	))
}

// RecordEnforcement counts one endpoint enforcement result.
// result is limited to allow, deny, or hold.
func RecordEnforcement(ctx context.Context, result string) {
	in := current()
	if in == nil || in.enforcement == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	in.enforcement.Add(ctx, 1, metric.WithAttributes(
		attribute.String("result", oneOf(result, "allow", "deny", "hold")),
	))
}

// RecordSpendUSD adds priced usage. Non-finite and negative amounts are ignored.
func RecordSpendUSD(ctx context.Context, usd float64) {
	in := current()
	if in == nil || in.spendUSD == nil || usd <= 0 || usd != usd {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	in.spendUSD.Add(ctx, usd)
}

// RecordSpendDecision counts one spend decision.
// action is limited to allow, warn, hold, or error.
func RecordSpendDecision(ctx context.Context, action string) {
	in := current()
	if in == nil || in.spendDecide == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	in.spendDecide.Add(ctx, 1, metric.WithAttributes(
		attribute.String("action", oneOf(action, "allow", "warn", "hold", "error")),
	))
}

// RecordKillPropagation records seconds from engage to the first endpoint ack.
func RecordKillPropagation(ctx context.Context, seconds float64) {
	in := current()
	if in == nil || in.killProp == nil || seconds < 0 || seconds != seconds {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	in.killProp.Record(ctx, seconds)
}

// RecordKillEvent counts a kill-switch phase: engage, ack, or release.
func RecordKillEvent(ctx context.Context, phase string) {
	in := current()
	if in == nil || in.killEvents == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	in.killEvents.Add(ctx, 1, metric.WithAttributes(
		attribute.String("phase", oneOf(phase, "engage", "ack", "release")),
	))
}
