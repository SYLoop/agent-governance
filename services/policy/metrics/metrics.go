// Package metrics records policy-push propagation for Prometheus.
// The pending gauge is process-local: it counts receipts this process
// pushed and has not yet acked. It is not a cluster-wide total.
package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics is a private Prometheus registry for policy push.
type Metrics struct {
	reg     *prometheus.Registry
	push    *prometheus.CounterVec
	prop    prometheus.Histogram
	pending prometheus.Gauge
	auth    *prometheus.CounterVec
}

// New registers the policy-push collectors.
func New() *Metrics {
	reg := prometheus.NewRegistry()
	push := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "governance_policy_push_total",
		Help: "Policy push receipts recorded by this process, labelled by result.",
	}, []string{"result"})
	prop := prometheus.NewHistogram(prometheus.HistogramOpts{
		Name:    "governance_policy_push_propagation_seconds",
		Help:    "Seconds from a policy push receipt to the endpoint ack.",
		Buckets: []float64{.0005, .001, .0025, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
	})
	pending := prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "governance_policy_push_pending",
		Help: "Push receipts this process created that have not been acked.",
	})
	auth := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "governance_api_auth_requests_total",
		Help: "Authenticated API requests by method (jwt or legacy_header). Drives the API-key/header migration.",
	}, []string{"method"})
	reg.MustRegister(push, prop, pending, auth)
	return &Metrics{reg: reg, push: push, prop: prop, pending: pending, auth: auth}
}

// Handler serves this registry in Prometheus text format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.reg, promhttp.HandlerOpts{})
}

// PushOK counts receipts that were stored.
func (m *Metrics) PushOK(n int) {
	if n <= 0 {
		return
	}
	m.push.WithLabelValues("ok").Add(float64(n))
	m.pending.Add(float64(n))
}

// AuthRequest counts one request authenticated by method.
func (m *Metrics) AuthRequest(method string) {
	m.auth.WithLabelValues(method).Inc()
}

// PushError counts a failed push attempt.
func (m *Metrics) PushError() {
	m.push.WithLabelValues("error").Inc()
}

// Ack records one first-time acknowledgement and lowers the pending gauge.
func (m *Metrics) Ack(seconds float64) {
	m.prop.Observe(seconds)
	m.pending.Dec()
}

// Pending is the current gauge value.
func (m *Metrics) Pending() float64 {
	return readGauge(m.pending)
}

// PropagationSamples is the number of observations in the histogram.
func (m *Metrics) PropagationSamples() uint64 {
	return readHistogramCount(m.prop)
}

func readGauge(g prometheus.Gauge) float64 {
	metric := &dtoMetric{}
	return metric.writeGauge(g)
}
