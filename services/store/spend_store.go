package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// SpendBudget is one stored spend cap.
type SpendBudget struct {
	ID        string
	TenantID  string
	Scope     string
	ScopeID   string
	Period    string
	CapMicros int64
	WarnBPS   int64
	WarnText  string
}

// SpendUsage is one stored usage event in spend_ledger.
type SpendUsage struct {
	TenantID           string
	EventID            string
	TeamID             string
	UserID             string
	EndpointID         string
	HarnessID          string
	Model              string
	SessionID          string
	Repo               string
	InputTokens        int64
	OutputTokens       int64
	CacheTokens        int64
	OccurredAtUnixNano int64
	Metering           string
	CostMicros         int64
	Priced             bool
	Unmetered          bool
}

// SpendPeriod is the warning and hold mark for one budget period.
type SpendPeriod struct {
	TenantID            string
	BudgetID            string
	PeriodStartUnixNano int64
	Warned              bool
	HoldID              string
}

// SpendHighWater is the newest budget period the service has observed.
type SpendHighWater struct {
	TenantID            string
	BudgetID            string
	PeriodStartUnixNano int64
}

// SpendHold is one emitted cap hold.
type SpendHold struct {
	ID                  string
	TenantID            string
	BudgetID            string
	PeriodStartUnixNano int64
}

// SpendOverride is one approval that lifts a hold for a budget period.
type SpendOverride struct {
	ID                  string
	TenantID            string
	BudgetID            string
	PeriodStartUnixNano int64
	PeriodEndUnixNano   int64
	GrantedBy           string
	Note                string
	GrantedAtUnixNano   int64
}

// SpendState is all persisted spend rows for one tenant.
type SpendState struct {
	Budgets   []SpendBudget
	Usage     []SpendUsage
	Periods   []SpendPeriod
	HighWater []SpendHighWater
	Holds     []SpendHold
	Overrides []SpendOverride
}

// SpendAudit is one audit event committed with a spend ledger mutation.
type SpendAudit struct {
	TenantID string
	Actor    string
	Action   string
	Target   string
	Payload  []byte
	At       time.Time
}

// SpendTx is one tenant-scoped transaction over the spend ledger and audit log.
type SpendTx struct {
	tx       pgx.Tx
	tenantID string
}

// WithSpendTenant runs fn in a transaction scoped to tenantID. The focused
// tenant lock serializes ledger writes and audit chain appends for the tenant.
func (db *DB) WithSpendTenant(ctx context.Context, tenantID string, fn func(context.Context, *SpendTx) error) error {
	if err := checkUUID(tenantID); err != nil {
		return err
	}
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey(tenantID)); err != nil {
		return err
	}
	if err := fn(ctx, &SpendTx{tx: tx, tenantID: tenantID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// LoadSpendState reads every spend row for the transaction's tenant.
func (tx *SpendTx) LoadSpendState(ctx context.Context) (SpendState, error) {
	var state SpendState
	rows, err := tx.tx.Query(ctx, `
		SELECT id, tenant_id::text, scope, scope_id, period, cap_micros, warn_bps, warn_text
		FROM spend_budgets WHERE tenant_id = $1 ORDER BY id`, tx.tenantID)
	if err != nil {
		return SpendState{}, err
	}
	for rows.Next() {
		var b SpendBudget
		if err := rows.Scan(&b.ID, &b.TenantID, &b.Scope, &b.ScopeID, &b.Period, &b.CapMicros, &b.WarnBPS, &b.WarnText); err != nil {
			rows.Close()
			return SpendState{}, err
		}
		state.Budgets = append(state.Budgets, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return SpendState{}, err
	}

	rows, err = tx.tx.Query(ctx, `
		SELECT tenant_id::text, event_id, team_id, user_id, endpoint_id, harness_id,
		       model, session_id, repo, input_tokens, output_tokens, cache_tokens,
		       occurred_at_unix_nano, metering, cost_micros, priced, unmetered
		FROM spend_ledger WHERE tenant_id = $1 ORDER BY occurred_at_unix_nano, event_id`, tx.tenantID)
	if err != nil {
		return SpendState{}, err
	}
	for rows.Next() {
		var u SpendUsage
		if err := rows.Scan(&u.TenantID, &u.EventID, &u.TeamID, &u.UserID, &u.EndpointID, &u.HarnessID,
			&u.Model, &u.SessionID, &u.Repo, &u.InputTokens, &u.OutputTokens, &u.CacheTokens,
			&u.OccurredAtUnixNano, &u.Metering, &u.CostMicros, &u.Priced, &u.Unmetered); err != nil {
			rows.Close()
			return SpendState{}, err
		}
		state.Usage = append(state.Usage, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return SpendState{}, err
	}

	rows, err = tx.tx.Query(ctx, `
		SELECT tenant_id::text, budget_id, period_start_unix_nano, warned, hold_id
		FROM spend_periods WHERE tenant_id = $1 ORDER BY budget_id, period_start_unix_nano`, tx.tenantID)
	if err != nil {
		return SpendState{}, err
	}
	for rows.Next() {
		var p SpendPeriod
		if err := rows.Scan(&p.TenantID, &p.BudgetID, &p.PeriodStartUnixNano, &p.Warned, &p.HoldID); err != nil {
			rows.Close()
			return SpendState{}, err
		}
		state.Periods = append(state.Periods, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return SpendState{}, err
	}

	rows, err = tx.tx.Query(ctx, `
		SELECT tenant_id::text, budget_id, period_start_unix_nano
		FROM spend_high_water WHERE tenant_id = $1 ORDER BY budget_id`, tx.tenantID)
	if err != nil {
		return SpendState{}, err
	}
	for rows.Next() {
		var h SpendHighWater
		if err := rows.Scan(&h.TenantID, &h.BudgetID, &h.PeriodStartUnixNano); err != nil {
			rows.Close()
			return SpendState{}, err
		}
		state.HighWater = append(state.HighWater, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return SpendState{}, err
	}

	rows, err = tx.tx.Query(ctx, `
		SELECT id, tenant_id::text, budget_id, period_start_unix_nano
		FROM spend_holds WHERE tenant_id = $1 ORDER BY id`, tx.tenantID)
	if err != nil {
		return SpendState{}, err
	}
	for rows.Next() {
		var h SpendHold
		if err := rows.Scan(&h.ID, &h.TenantID, &h.BudgetID, &h.PeriodStartUnixNano); err != nil {
			rows.Close()
			return SpendState{}, err
		}
		state.Holds = append(state.Holds, h)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return SpendState{}, err
	}

	rows, err = tx.tx.Query(ctx, `
		SELECT tenant_id::text, budget_id, period_start_unix_nano, id, period_end_unix_nano,
		       granted_by, note, granted_at_unix_nano
		FROM spend_overrides WHERE tenant_id = $1
		ORDER BY budget_id, period_start_unix_nano`, tx.tenantID)
	if err != nil {
		return SpendState{}, err
	}
	for rows.Next() {
		var o SpendOverride
		if err := rows.Scan(&o.TenantID, &o.BudgetID, &o.PeriodStartUnixNano, &o.ID, &o.PeriodEndUnixNano,
			&o.GrantedBy, &o.Note, &o.GrantedAtUnixNano); err != nil {
			rows.Close()
			return SpendState{}, err
		}
		state.Overrides = append(state.Overrides, o)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return SpendState{}, err
	}
	return state, nil
}

// CommitSpendState writes the difference between before and after and appends
// audit events in the same transaction. The caller holds the tenant lock.
func (tx *SpendTx) CommitSpendState(ctx context.Context, before, after SpendState, audits []SpendAudit) error {
	beforeBudgets := make(map[string]SpendBudget, len(before.Budgets))
	for _, b := range before.Budgets {
		beforeBudgets[b.ID] = b
	}
	for _, b := range after.Budgets {
		prev, ok := beforeBudgets[b.ID]
		var err error
		if !ok {
			_, err = tx.tx.Exec(ctx, `
				INSERT INTO spend_budgets (
					id, tenant_id, scope, scope_id, period, cap_micros, warn_bps, warn_text
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				b.ID, tx.tenantID, b.Scope, b.ScopeID, b.Period, b.CapMicros, b.WarnBPS, b.WarnText)
		} else if prev != b {
			_, err = tx.tx.Exec(ctx, `
				UPDATE spend_budgets
				SET cap_micros = $2, warn_bps = $3, warn_text = $4
				WHERE id = $1 AND tenant_id = $5`,
				b.ID, b.CapMicros, b.WarnBPS, b.WarnText, tx.tenantID)
		}
		if err != nil {
			return mapErr(err)
		}
	}

	beforeUsage := make(map[string]SpendUsage, len(before.Usage))
	for _, u := range before.Usage {
		beforeUsage[u.EventID] = u
	}
	for _, u := range after.Usage {
		if _, ok := beforeUsage[u.EventID]; ok {
			continue
		}
		at := time.Unix(0, u.OccurredAtUnixNano).UTC()
		_, err := tx.tx.Exec(ctx, `
			INSERT INTO spend_ledger (
				tenant_id, event_id, team_id, user_id, endpoint_id, harness_id, model,
				session_id, repo, input_tokens, output_tokens, cache_tokens,
				occurred_at, occurred_at_unix_nano, metering, cost_micros, priced, unmetered
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`,
			tx.tenantID, u.EventID, u.TeamID, u.UserID, u.EndpointID, u.HarnessID, u.Model,
			u.SessionID, u.Repo, u.InputTokens, u.OutputTokens, u.CacheTokens,
			at, u.OccurredAtUnixNano, u.Metering, u.CostMicros, u.Priced, u.Unmetered)
		if err != nil {
			return mapErr(err)
		}
	}

	type periodKey struct {
		budgetID string
		start    int64
	}
	beforePeriods := make(map[periodKey]SpendPeriod, len(before.Periods))
	for _, p := range before.Periods {
		beforePeriods[periodKey{p.BudgetID, p.PeriodStartUnixNano}] = p
	}
	for _, p := range after.Periods {
		prev, ok := beforePeriods[periodKey{p.BudgetID, p.PeriodStartUnixNano}]
		if ok && prev == p {
			continue
		}
		_, err := tx.tx.Exec(ctx, `
			INSERT INTO spend_periods (tenant_id, budget_id, period_start_unix_nano, warned, hold_id)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (tenant_id, budget_id, period_start_unix_nano)
			DO UPDATE SET warned = EXCLUDED.warned, hold_id = EXCLUDED.hold_id`,
			tx.tenantID, p.BudgetID, p.PeriodStartUnixNano, p.Warned, p.HoldID)
		if err != nil {
			return mapErr(err)
		}
	}

	beforeHigh := make(map[string]SpendHighWater, len(before.HighWater))
	for _, h := range before.HighWater {
		beforeHigh[h.BudgetID] = h
	}
	for _, h := range after.HighWater {
		prev, ok := beforeHigh[h.BudgetID]
		if ok && prev == h {
			continue
		}
		_, err := tx.tx.Exec(ctx, `
			INSERT INTO spend_high_water (tenant_id, budget_id, period_start_unix_nano)
			VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id, budget_id)
			DO UPDATE SET period_start_unix_nano = EXCLUDED.period_start_unix_nano`,
			tx.tenantID, h.BudgetID, h.PeriodStartUnixNano)
		if err != nil {
			return mapErr(err)
		}
	}

	beforeHolds := make(map[string]SpendHold, len(before.Holds))
	for _, h := range before.Holds {
		beforeHolds[h.ID] = h
	}
	for _, h := range after.Holds {
		if _, ok := beforeHolds[h.ID]; ok {
			continue
		}
		_, err := tx.tx.Exec(ctx, `
			INSERT INTO spend_holds (id, tenant_id, budget_id, period_start_unix_nano)
			VALUES ($1, $2, $3, $4)`,
			h.ID, tx.tenantID, h.BudgetID, h.PeriodStartUnixNano)
		if err != nil {
			return mapErr(err)
		}
	}

	beforeOverrides := make(map[periodKey]SpendOverride, len(before.Overrides))
	for _, o := range before.Overrides {
		beforeOverrides[periodKey{o.BudgetID, o.PeriodStartUnixNano}] = o
	}
	for _, o := range after.Overrides {
		if _, ok := beforeOverrides[periodKey{o.BudgetID, o.PeriodStartUnixNano}]; ok {
			continue
		}
		at := time.Unix(0, o.GrantedAtUnixNano).UTC()
		_, err := tx.tx.Exec(ctx, `
			INSERT INTO spend_overrides (
				tenant_id, budget_id, period_start_unix_nano, id, period_end_unix_nano,
				granted_by, note, granted_at, granted_at_unix_nano
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			tx.tenantID, o.BudgetID, o.PeriodStartUnixNano, o.ID, o.PeriodEndUnixNano,
			o.GrantedBy, o.Note, at, o.GrantedAtUnixNano)
		if err != nil {
			return mapErr(err)
		}
	}

	for _, ev := range audits {
		if ev.TenantID != "" && ev.TenantID != tx.tenantID {
			return fmt.Errorf("%w: audit tenant", ErrInvalid)
		}
		actor, err := cleanActor(ev.Actor)
		if err != nil {
			return err
		}
		action := strings.TrimSpace(ev.Action)
		target := strings.TrimSpace(ev.Target)
		if action == "" || target == "" {
			return fmt.Errorf("%w: audit", ErrInvalid)
		}
		if err := appendAuditRaw(ctx, tx.tx, tx.tenantID, actor, action, target, ev.Payload, ev.At.UTC()); err != nil {
			return err
		}
	}
	return nil
}
