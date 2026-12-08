package datastore

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// ExplainAnalyze runs EXPLAIN (ANALYZE, BUFFERS) and returns the text plan.
// The query uses extended-protocol parameters, so values are not inlined.
func ExplainAnalyze(ctx context.Context, conn *pgx.Conn, query string, args ...any) (string, error) {
	rows, err := conn.Query(ctx, "EXPLAIN (ANALYZE, BUFFERS) "+query, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return "", err
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if b.Len() == 0 {
		return "", fmt.Errorf("explain returned no rows")
	}
	return b.String(), nil
}

// ExplainWarm runs the plan n times and returns every run plus the last one.
func ExplainWarm(ctx context.Context, conn *pgx.Conn, n int, query string, args ...any) (combined string, last string, err error) {
	if n < 1 {
		n = 1
	}
	var b strings.Builder
	for i := 1; i <= n; i++ {
		plan, err := ExplainAnalyze(ctx, conn, query, args...)
		if err != nil {
			return "", "", err
		}
		fmt.Fprintf(&b, "-- run %d of %d\n%s\n", i, n, plan)
		last = plan
	}
	return b.String(), last, nil
}
