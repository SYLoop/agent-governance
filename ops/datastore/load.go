package datastore

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// LoadResult is one measured run. RPS is successful requests over wall time.
type LoadResult struct {
	Name            string  `json:"name"`
	Concurrency     int     `json:"concurrency"`
	DurationSeconds float64 `json:"duration_seconds"`
	Requests        int64   `json:"requests"`
	Errors          int64   `json:"errors"`
	RPS             float64 `json:"rps"`
	P50Millis       float64 `json:"p50_ms"`
	P99Millis       float64 `json:"p99_ms"`
}

// LoadInsert inserts SQL for duration at the given concurrency.
// simpleProtocol avoids prepared statements so the same call can run
// through PgBouncer in transaction pooling mode.
func LoadInsert(ctx context.Context, dsn, name, sql string, concurrency int, duration time.Duration, simpleProtocol bool, args func(i int64) []any) (LoadResult, error) {
	if concurrency < 1 {
		return LoadResult{}, fmt.Errorf("concurrency must be >= 1")
	}
	if duration <= 0 {
		return LoadResult{}, fmt.Errorf("duration must be > 0")
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return LoadResult{}, err
	}
	cfg.MaxConns = int32(concurrency)
	if simpleProtocol {
		cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return LoadResult{}, err
	}
	defer pool.Close()

	runCtx, cancel := context.WithTimeout(ctx, duration)
	defer cancel()

	var requests atomic.Int64
	var failures atomic.Int64
	var seq atomic.Int64
	latencies := make([][]float64, concurrency)
	var wg sync.WaitGroup
	errCh := make(chan error, concurrency)
	start := time.Now()
	for w := 0; w < concurrency; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			conn, err := pool.Acquire(runCtx)
			if err != nil {
				if runCtx.Err() != nil {
					return
				}
				errCh <- err
				return
			}
			defer conn.Release()
			for {
				if runCtx.Err() != nil {
					return
				}
				n := seq.Add(1)
				began := time.Now()
				_, err := conn.Exec(runCtx, sql, args(n)...)
				if err != nil {
					if runCtx.Err() != nil {
						return
					}
					failures.Add(1)
					requests.Add(1)
					continue
				}
				latencies[id] = append(latencies[id], float64(time.Since(began).Microseconds())/1000)
				requests.Add(1)
			}
		}(w)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		if err != nil {
			return LoadResult{}, err
		}
	}
	elapsed := time.Since(start).Seconds()
	var merged []float64
	for _, part := range latencies {
		merged = append(merged, part...)
	}
	reqs := requests.Load()
	errs := failures.Load()
	return LoadResult{
		Name:            name,
		Concurrency:     concurrency,
		DurationSeconds: elapsed,
		Requests:        reqs,
		Errors:          errs,
		RPS:             ComputeRPS(reqs, errs, elapsed),
		P50Millis:       Percentile(merged, 0.50),
		P99Millis:       Percentile(merged, 0.99),
	}, nil
}

// Analyze updates planner statistics.
func Analyze(ctx context.Context, conn *pgx.Conn, table string) error {
	if !dbNameRe.MatchString(table) {
		return fmt.Errorf("invalid table %q", table)
	}
	_, err := conn.Exec(ctx, `ANALYZE `+table)
	return err
}
