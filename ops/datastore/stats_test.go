package datastore

import "testing"

func TestComputeRPS(t *testing.T) {
	if got := ComputeRPS(100, 0, 4); got != 25 {
		t.Fatalf("rps = %v", got)
	}
	if got := ComputeRPS(100, 10, 2); got != 45 {
		t.Fatalf("rps with errors = %v", got)
	}
	if got := ComputeRPS(10, 0, 0); got != 0 {
		t.Fatalf("zero duration = %v", got)
	}
	if got := ComputeRPS(3, 3, 1); got != 0 {
		t.Fatalf("all failed = %v", got)
	}
}

func TestPercentile(t *testing.T) {
	samples := []float64{5, 1, 4, 2, 3}
	if got := Percentile(samples, 0.50); got != 3 {
		t.Fatalf("p50 = %v", got)
	}
	if got := Percentile(samples, 1); got != 5 {
		t.Fatalf("p100 = %v", got)
	}
	if got := Percentile(nil, 0.99); got != 0 {
		t.Fatalf("empty = %v", got)
	}
	if samples[0] != 5 {
		t.Fatal("input was sorted in place")
	}
}

func TestLastExecutionTimeMS(t *testing.T) {
	text := "Planning Time: 0.100 ms\nExecution Time: 1.250 ms\nExecution Time: 0.875 ms\n"
	got, ok := LastExecutionTimeMS(text)
	if !ok || got != 0.875 {
		t.Fatalf("time = %v ok=%v", got, ok)
	}
	if _, ok := LastExecutionTimeMS("no plan"); ok {
		t.Fatal("missing marker reported ok")
	}
}

func TestFirstScanNode(t *testing.T) {
	text := "Aggregate\n  ->  Seq Scan on spend_events\n        Filter: (model = $2)\n"
	if got := FirstScanNode(text); got != "Seq Scan on spend_events" {
		t.Fatalf("scan = %q", got)
	}
	indexed := "  ->  Index Scan using spend_events_tenant_model_time on spend_events\n"
	if got := FirstScanNode(indexed); !stringsHasPrefix(got, "Index Scan using") {
		t.Fatalf("scan = %q", got)
	}
}

func stringsHasPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && s[:len(prefix)] == prefix
}
