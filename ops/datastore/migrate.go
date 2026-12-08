package datastore

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	phaseText int32 = iota
	phaseDual
	phaseJSON
)

const (
	labTenant   = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	labEndpoint = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

// PhaseResult counts requests whose start fell in that migration phase.
type PhaseResult struct {
	Name     string `json:"name"`
	Requests int64  `json:"requests"`
	Errors   int64  `json:"errors"`
}

// MigrationResult is the expand/contract demo.
type MigrationResult struct {
	Concurrency  int           `json:"concurrency"`
	Requests     int64         `json:"requests"`
	Errors       int64         `json:"errors"`
	Retries      int64         `json:"retries"`
	SampleError  string        `json:"sample_error,omitempty"`
	Phases       []PhaseResult `json:"phases"`
	ExpandMS     float64       `json:"expand_ms"`
	BackfillMS   float64       `json:"backfill_ms"`
	BackfillRows int64         `json:"backfill_rows"`
	ValidateMS   float64       `json:"validate_ms"`
	ContractMS   float64       `json:"contract_ms"`
}

// MigrateConfig controls the online migration demo.
type MigrateConfig struct {
	Concurrency int
	Hold        time.Duration
}

// RunMigration keeps insert-and-read traffic running through expand,
// backfill, and contract. A request that exhausts retries counts as an error.
func RunMigration(ctx context.Context, dsn string, cfg MigrateConfig) (MigrationResult, error) {
	if cfg.Concurrency < 1 {
		return MigrationResult{}, fmt.Errorf("concurrency must be >= 1")
	}
	if cfg.Hold <= 0 {
		cfg.Hold = 200 * time.Millisecond
	}
	var phase atomic.Int32
	phase.Store(phaseText)
	var requests atomic.Int64
	var failures atomic.Int64
	var retries atomic.Int64
	var sample atomic.Value
	slots := map[string]*phaseSlot{
		"expand":   {},
		"backfill": {},
		"contract": {},
	}
	var current atomic.Value
	current.Store("expand")

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	errCh := make(chan error, cfg.Concurrency)
	for i := 0; i < cfg.Concurrency; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			conn, err := pgx.Connect(runCtx, dsn)
			if err != nil {
				errCh <- err
				return
			}
			defer func() { _ = conn.Close(context.Background()) }()
			var n int64
			for {
				if runCtx.Err() != nil {
					return
				}
				n++
				slotName, _ := current.Load().(string)
				slot := slots[slotName]
				err := migrateOnce(runCtx, &conn, dsn, &phase, &retries, worker, n)
				if runCtx.Err() != nil {
					return
				}
				requests.Add(1)
				if slot != nil {
					slot.requests.Add(1)
				}
				if err != nil {
					failures.Add(1)
					if sample.Load() == nil {
						sample.Store(err.Error())
					}
					if slot != nil {
						slot.errors.Add(1)
					}
				}
			}
		}(i)
	}

	// Let the old shape serve before the first DDL.
	if err := hold(runCtx, cfg.Hold); err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, err
	}

	ddl, err := pgx.Connect(ctx, dsn)
	if err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, err
	}
	defer func() { _ = ddl.Close(ctx) }()

	expandStart := time.Now()
	if _, err := ddl.Exec(ctx, `ALTER TABLE endpoint_events ADD COLUMN payload_json jsonb`); err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, fmt.Errorf("expand: %w", err)
	}
	expandMS := millis(expandStart)
	if err := hold(runCtx, cfg.Hold); err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, err
	}

	current.Store("backfill")
	phase.Store(phaseDual)
	backfillStart := time.Now()
	rows, err := backfill(ctx, ddl)
	if err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, err
	}
	backfillMS := millis(backfillStart)
	if _, err := ddl.Exec(ctx, `ALTER TABLE endpoint_events ADD CONSTRAINT endpoint_events_payload_json_present CHECK (payload_json IS NOT NULL) NOT VALID`); err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, fmt.Errorf("constraint: %w", err)
	}
	validateStart := time.Now()
	var validateErr error
	for attempt := 0; attempt < 5; attempt++ {
		if _, validateErr = ddl.Exec(ctx, `ALTER TABLE endpoint_events VALIDATE CONSTRAINT endpoint_events_payload_json_present`); validateErr == nil {
			break
		}
		if _, err := backfill(ctx, ddl); err != nil {
			cancel()
			wg.Wait()
			return MigrationResult{}, err
		}
	}
	if validateErr != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, fmt.Errorf("validate: %w", validateErr)
	}
	validateMS := millis(validateStart)
	if err := hold(runCtx, cfg.Hold); err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, err
	}

	current.Store("contract")
	contractStart := time.Now()
	// Dropping NOT NULL is the expand step for the contract: new writes can
	// omit payload while old writes still fill it. The column drop follows.
	if _, err := ddl.Exec(ctx, `ALTER TABLE endpoint_events ALTER COLUMN payload DROP NOT NULL`); err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, fmt.Errorf("payload nullable: %w", err)
	}
	phase.Store(phaseJSON)
	if err := hold(runCtx, cfg.Hold); err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, err
	}
	if _, err := ddl.Exec(ctx, `ALTER TABLE endpoint_events DROP COLUMN payload`); err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, fmt.Errorf("contract: %w", err)
	}
	contractMS := millis(contractStart)
	if err := hold(runCtx, cfg.Hold); err != nil {
		cancel()
		wg.Wait()
		return MigrationResult{}, err
	}

	cancel()
	wg.Wait()
	close(errCh)
	for connErr := range errCh {
		if connErr != nil && ctx.Err() == nil {
			return MigrationResult{}, connErr
		}
	}

	order := []string{"expand", "backfill", "contract"}
	phases := make([]PhaseResult, 0, len(order))
	for _, name := range order {
		phases = append(phases, PhaseResult{
			Name:     name,
			Requests: slots[name].requests.Load(),
			Errors:   slots[name].errors.Load(),
		})
	}
	result := MigrationResult{
		Concurrency:  cfg.Concurrency,
		Requests:     requests.Load(),
		Errors:       failures.Load(),
		Retries:      retries.Load(),
		SampleError:  sampleString(sample),
		Phases:       phases,
		ExpandMS:     expandMS,
		BackfillMS:   backfillMS,
		BackfillRows: rows,
		ValidateMS:   validateMS,
		ContractMS:   contractMS,
	}
	for _, phase := range result.Phases {
		if phase.Requests == 0 {
			return result, fmt.Errorf("phase %s served no requests", phase.Name)
		}
	}
	return result, nil
}

type phaseSlot struct {
	requests atomic.Int64
	errors   atomic.Int64
}

func sampleString(v atomic.Value) string {
	s, _ := v.Load().(string)
	return s
}

func hold(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func millis(start time.Time) float64 {
	return float64(time.Since(start).Microseconds()) / 1000
}

func backfill(ctx context.Context, conn *pgx.Conn) (int64, error) {
	var total int64
	quiet := 0
	for {
		tag, err := conn.Exec(ctx, `
			UPDATE endpoint_events
			SET payload_json = payload::jsonb
			WHERE id IN (
				SELECT id FROM endpoint_events
				WHERE payload_json IS NULL
				ORDER BY id
				LIMIT 5000
			)`)
		if err != nil {
			return total, fmt.Errorf("backfill: %w", err)
		}
		n := tag.RowsAffected()
		total += n
		var left int64
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM endpoint_events WHERE payload_json IS NULL`).Scan(&left); err != nil {
			return total, err
		}
		if n == 0 && left == 0 {
			quiet++
			if quiet >= 2 {
				return total, nil
			}
			if err := hold(ctx, 30*time.Millisecond); err != nil {
				return total, err
			}
			continue
		}
		quiet = 0
	}
}

func migrateOnce(ctx context.Context, conn **pgx.Conn, dsn string, phase *atomic.Int32, retries *atomic.Int64, worker int, n int64) error {
	payload := fmt.Sprintf(`{"n":%d,"worker":%d}`, n, worker)
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err = writeAndRead(ctx, *conn, phase.Load(), payload)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !retryableMigration(err) {
			return err
		}
		retries.Add(1)
		_ = (*conn).Close(ctx)
		next, dialErr := pgx.Connect(ctx, dsn)
		if dialErr != nil {
			return dialErr
		}
		*conn = next
	}
	return err
}

func writeAndRead(ctx context.Context, conn *pgx.Conn, phase int32, payload string) error {
	var id int64
	switch phase {
	case phaseText:
		if err := conn.QueryRow(ctx, `
			INSERT INTO endpoint_events (tenant_id, endpoint_id, kind, payload)
			VALUES ($1, $2, 'heartbeat', $3)
			RETURNING id`, labTenant, labEndpoint, payload).Scan(&id); err != nil {
			return err
		}
		var ok bool
		if err := conn.QueryRow(ctx, `SELECT payload = $2 FROM endpoint_events WHERE id = $1`, id, payload).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("payload mismatch")
		}
	case phaseDual:
		if err := conn.QueryRow(ctx, `
			INSERT INTO endpoint_events (tenant_id, endpoint_id, kind, payload, payload_json)
			VALUES ($1, $2, 'heartbeat', $3, $4::jsonb)
			RETURNING id`, labTenant, labEndpoint, payload, payload).Scan(&id); err != nil {
			return err
		}
		var ok bool
		if err := conn.QueryRow(ctx, `
			SELECT payload = $2 AND payload_json = $3::jsonb
			FROM endpoint_events WHERE id = $1`, id, payload, payload).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("payload mismatch")
		}
	default:
		if err := conn.QueryRow(ctx, `
			INSERT INTO endpoint_events (tenant_id, endpoint_id, kind, payload_json)
			VALUES ($1, $2, 'heartbeat', $3::jsonb)
			RETURNING id`, labTenant, labEndpoint, payload).Scan(&id); err != nil {
			return err
		}
		var ok bool
		if err := conn.QueryRow(ctx, `SELECT payload_json = $2::jsonb FROM endpoint_events WHERE id = $1`, id, payload).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("payload mismatch")
		}
	}
	return nil
}

func retryableMigration(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "42703", "0A000", "40P01", "55P03", "23514", "23502":
			return true
		}
	}
	msg := err.Error()
	return strings.Contains(msg, "cached plan") || strings.Contains(msg, "conn closed") || strings.Contains(msg, "connection reset")
}
