package metrics

import (
	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
)

type dtoMetric struct {
	m dto.Metric
}

func (d *dtoMetric) writeGauge(g prometheus.Gauge) float64 {
	if err := g.Write(&d.m); err != nil {
		return 0
	}
	if d.m.Gauge == nil || d.m.Gauge.Value == nil {
		return 0
	}
	return *d.m.Gauge.Value
}

func readHistogramCount(h prometheus.Histogram) uint64 {
	var m dto.Metric
	if err := h.Write(&m); err != nil || m.Histogram == nil || m.Histogram.SampleCount == nil {
		return 0
	}
	return *m.Histogram.SampleCount
}
