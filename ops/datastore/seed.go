package datastore

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Tenants and models used by the seed. The explain query uses the first of each.
var (
	SeedTenants = []string{
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
		"33333333-3333-4333-8333-333333333333",
		"44444444-4444-4444-8444-444444444444",
	}
	SeedModels = []string{"claude", "gpt", "gemini"}
	seedDays   = 30
)

// SeedPlan is the predicate the explain benchmarks use.
type SeedPlan struct {
	Rows   int
	Tenant string
	Model  string
	From   time.Time
	To     time.Time
}

// SeedSpend copies the same logical rows into the heap table and the
// partitioned table. occurred_at spans the last 30 days.
func SeedSpend(ctx context.Context, conn *pgx.Conn, rows int, now time.Time) (SeedPlan, error) {
	if rows < seedDays {
		return SeedPlan{}, fmt.Errorf("seed rows must be >= %d", seedDays)
	}
	now = now.UTC()
	base := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	plan := SeedPlan{
		Rows:   rows,
		Tenant: SeedTenants[0],
		Model:  SeedModels[0],
		From:   base.AddDate(0, 0, -2),
	}
	plan.To = plan.From.AddDate(0, 0, 1)
	endpoint := "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	pairs := len(SeedTenants) * len(SeedModels)

	source := make([][]any, rows)
	for i := 0; i < rows; i++ {
		combo := i % pairs
		day := (i / pairs) % seedDays
		at := base.AddDate(0, 0, -day).Add(12 * time.Hour)
		source[i] = []any{
			SeedTenants[combo%len(SeedTenants)],
			endpoint,
			SeedModels[combo/len(SeedTenants)],
			int32(10 + i%50),
			int64(1000 + i%50),
			at,
		}
	}
	cols := []string{"tenant_id", "endpoint_id", "model", "tokens", "cost_micros", "occurred_at"}
	if _, err := conn.CopyFrom(ctx, pgx.Identifier{"spend_events"}, cols, pgx.CopyFromRows(source)); err != nil {
		return SeedPlan{}, fmt.Errorf("copy spend_events: %w", err)
	}
	if _, err := conn.CopyFrom(ctx, pgx.Identifier{"spend_events_part"}, cols, pgx.CopyFromRows(source)); err != nil {
		return SeedPlan{}, fmt.Errorf("copy spend_events_part: %w", err)
	}
	return plan, nil
}

// SpendQuery is the tuning query: one tenant, one model, one day.
const SpendQuery = `
SELECT count(*)::bigint, coalesce(sum(tokens), 0)::bigint
FROM spend_events
WHERE tenant_id = $1
  AND model = $2
  AND occurred_at >= $3
  AND occurred_at < $4`

// SpendPartQuery is the same predicate on the partitioned table.
const SpendPartQuery = `
SELECT count(*)::bigint, coalesce(sum(tokens), 0)::bigint
FROM spend_events_part
WHERE tenant_id = $1
  AND model = $2
  AND occurred_at >= $3
  AND occurred_at < $4`

// AuditInsertSQL is one audit ingestion request.
const AuditInsertSQL = `
INSERT INTO audit_ingest (tenant_id, ts, action, payload)
VALUES ($1, $2, 'model_call', $3::jsonb)`

// SpendInsertSQL is one spend ingestion request.
const SpendInsertSQL = `
INSERT INTO spend_events (tenant_id, endpoint_id, model, tokens, cost_micros, occurred_at)
VALUES ($1, $2, 'claude', 10, 1000, $3)`

// AuditArgs builds parameters for audit insert n.
func AuditArgs(n int64) []any {
	return []any{SeedTenants[0], time.Now().UTC(), fmt.Sprintf(`{"n":%d}`, n)}
}

// SpendArgs builds parameters for spend insert n.
func SpendArgs(n int64) []any {
	return []any{SeedTenants[0], labEndpoint, time.Now().UTC()}
}
