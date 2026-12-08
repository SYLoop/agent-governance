package datastore

import (
	"math"
	"sort"
	"strconv"
	"strings"
)

// ComputeRPS is successful requests divided by wall-clock seconds.
// requests includes failures. A non-positive duration yields 0.
func ComputeRPS(requests, errors int64, seconds float64) float64 {
	ok := requests - errors
	if seconds <= 0 || ok <= 0 {
		return 0
	}
	return float64(ok) / seconds
}

// Percentile returns the nearest-rank value. p is in [0, 1].
// The input is not modified.
func Percentile(samples []float64, p float64) float64 {
	if len(samples) == 0 {
		return 0
	}
	sorted := append([]float64(nil), samples...)
	sort.Float64s(sorted)
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

// LastExecutionTimeMS reads the last "Execution Time: N ms" line.
func LastExecutionTimeMS(explain string) (float64, bool) {
	const marker = "Execution Time:"
	last := -1
	from := 0
	for {
		i := strings.Index(explain[from:], marker)
		if i < 0 {
			break
		}
		last = from + i
		from = last + len(marker)
	}
	if last < 0 {
		return 0, false
	}
	rest := strings.TrimSpace(explain[last+len(marker):])
	field := rest
	if sp := strings.IndexAny(rest, " \t\r\n"); sp >= 0 {
		field = rest[:sp]
	}
	ms, err := strconv.ParseFloat(field, 64)
	if err != nil {
		return 0, false
	}
	return ms, true
}

// FirstScanNode returns the first scan line in an EXPLAIN plan.
func FirstScanNode(explain string) string {
	for _, line := range strings.Split(explain, "\n") {
		trim := strings.TrimSpace(line)
		trim = strings.TrimPrefix(trim, "-> ")
		trim = strings.TrimSpace(trim)
		switch {
		case strings.HasPrefix(trim, "Parallel Seq Scan"),
			strings.HasPrefix(trim, "Parallel Index Scan"),
			strings.HasPrefix(trim, "Parallel Index Only Scan"),
			strings.HasPrefix(trim, "Seq Scan"),
			strings.HasPrefix(trim, "Index Scan"),
			strings.HasPrefix(trim, "Index Only Scan"),
			strings.HasPrefix(trim, "Bitmap Index Scan"),
			strings.HasPrefix(trim, "Bitmap Heap Scan"):
			return trim
		}
	}
	return ""
}
