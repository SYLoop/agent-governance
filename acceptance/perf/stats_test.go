package main

import "testing"

func TestPercentileNearestRank(t *testing.T) {
	samples := []float64{10, 20, 30, 40, 100}
	if got := percentile(samples, 0.50); got != 30 {
		t.Fatalf("p50 %v", got)
	}
	if got := percentile(samples, 0.95); got != 100 {
		t.Fatalf("p95 %v", got)
	}
	if got := percentile(samples, 0.99); got != 100 {
		t.Fatalf("p99 %v", got)
	}
	if got := percentile(nil, 0.5); got != 0 {
		t.Fatalf("empty %v", got)
	}
}
