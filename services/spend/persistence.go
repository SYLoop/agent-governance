package spend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	contract "github.com/SYLoop/agent-governance/contracts/spend"
	"github.com/SYLoop/agent-governance/services/store"
)

// tenantState is one tenant's slice of the spend ledger.
type tenantState struct {
	budgets   map[string]storedBudget
	usage     map[string]storedUsage
	periods   map[string]map[int64]periodState
	highWater map[string]int64
	highSet   map[string]bool
	holds     map[string]storedHold
	overrides map[string]storedOverride
}

type ledgerTx interface {
	load(context.Context) (tenantState, error)
	commit(context.Context, tenantState, tenantState, []AuditEvent) error
}

type ledgerBackend interface {
	withTenant(context.Context, string, func(context.Context, ledgerTx) error) error
}

type postgresBackend struct {
	db *store.DB
}

type postgresTx struct {
	tx *store.SpendTx
}

// NewWithStore returns a spend service whose ledger is persisted in
// PostgreSQL through store.DB. Each mutation reloads the tenant state under a
// tenant lock and commits the ledger diff and audit events in one transaction.
// A nil db falls back to the in-memory ledger.
func NewWithStore(db *store.DB, table Table, emitter AuditEmitter) (*Service, error) {
	svc, err := New(table, emitter)
	if err != nil {
		return nil, err
	}
	if db != nil {
		svc.backend = postgresBackend{db: db}
	}
	return svc, nil
}

func (b postgresBackend) withTenant(ctx context.Context, tenantID string, fn func(context.Context, ledgerTx) error) error {
	err := b.db.WithSpendTenant(ctx, tenantID, func(ctx context.Context, tx *store.SpendTx) error {
		return fn(ctx, postgresTx{tx: tx})
	})
	return mapStoreErr(err)
}

func (t postgresTx) load(ctx context.Context) (tenantState, error) {
	state, err := t.tx.LoadSpendState(ctx)
	if err != nil {
		return tenantState{}, mapStoreErr(err)
	}
	return stateFromStore(state), nil
}

func (t postgresTx) commit(ctx context.Context, before, after tenantState, events []AuditEvent) error {
	audits := make([]store.SpendAudit, 0, len(events))
	for _, ev := range events {
		payload := ev.Payload
		if payload == nil {
			payload = map[string]string{}
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		actor := strings.TrimSpace(ev.Actor)
		if actor == "" {
			actor = auditActor
		}
		target := strings.TrimSpace(ev.Target)
		if target == "" {
			target = ev.TenantID
		}
		audits = append(audits, store.SpendAudit{
			TenantID: ev.TenantID,
			Actor:    actor,
			Action:   ev.Action,
			Target:   target,
			Payload:  raw,
			At:       ev.At,
		})
	}
	err := t.tx.CommitSpendState(ctx, stateToStore(before), stateToStore(after), audits)
	return mapStoreErr(err)
}

func mapStoreErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, store.ErrConflict):
		return fmt.Errorf("%w: %v", ErrConflict, err)
	case errors.Is(err, store.ErrInvalid):
		return fmt.Errorf("%w: %v", ErrValidation, err)
	case errors.Is(err, store.ErrNotFound):
		return ErrNotFound
	default:
		return err
	}
}

func stateFromStore(state store.SpendState) tenantState {
	out := tenantState{
		budgets:   make(map[string]storedBudget, len(state.Budgets)),
		usage:     make(map[string]storedUsage, len(state.Usage)),
		periods:   make(map[string]map[int64]periodState),
		highWater: make(map[string]int64, len(state.HighWater)),
		highSet:   make(map[string]bool, len(state.HighWater)),
		holds:     make(map[string]storedHold, len(state.Holds)),
		overrides: make(map[string]storedOverride, len(state.Overrides)),
	}
	for _, b := range state.Budgets {
		out.budgets[b.ID] = storedBudget{
			id:       b.ID,
			tenant:   b.TenantID,
			scope:    b.Scope,
			scopeID:  b.ScopeID,
			period:   b.Period,
			cap:      b.CapMicros,
			warnBPS:  b.WarnBPS,
			warnText: b.WarnText,
		}
	}
	for _, u := range state.Usage {
		ev := contract.UsageEvent{
			EventID:      u.EventID,
			TenantID:     u.TenantID,
			TeamID:       u.TeamID,
			UserID:       u.UserID,
			EndpointID:   u.EndpointID,
			HarnessID:    u.HarnessID,
			Model:        u.Model,
			SessionID:    u.SessionID,
			Repo:         u.Repo,
			InputTokens:  u.InputTokens,
			OutputTokens: u.OutputTokens,
			CacheTokens:  u.CacheTokens,
			OccurredAt:   time.Unix(0, u.OccurredAtUnixNano).UTC(),
			Metering:     contract.Metering(u.Metering),
		}
		out.usage[usageKey(ev.TenantID, ev.EventID)] = storedUsage{
			ev:        ev,
			cost:      u.CostMicros,
			priced:    u.Priced,
			unmetered: u.Unmetered,
		}
	}
	for _, p := range state.Periods {
		m := out.periods[p.BudgetID]
		if m == nil {
			m = map[int64]periodState{}
			out.periods[p.BudgetID] = m
		}
		m[p.PeriodStartUnixNano] = periodState{warned: p.Warned, holdID: p.HoldID}
	}
	for _, h := range state.HighWater {
		out.highWater[h.BudgetID] = h.PeriodStartUnixNano
		out.highSet[h.BudgetID] = true
	}
	for _, h := range state.Holds {
		out.holds[h.ID] = storedHold{
			id:          h.ID,
			budgetID:    h.BudgetID,
			tenantID:    h.TenantID,
			periodStart: time.Unix(0, h.PeriodStartUnixNano).UTC(),
		}
	}
	for _, o := range state.Overrides {
		out.overrides[overrideKey(o.BudgetID, time.Unix(0, o.PeriodStartUnixNano).UTC())] = storedOverride{
			id:        o.ID,
			tenantID:  o.TenantID,
			budgetID:  o.BudgetID,
			start:     time.Unix(0, o.PeriodStartUnixNano).UTC(),
			end:       time.Unix(0, o.PeriodEndUnixNano).UTC(),
			grantedBy: o.GrantedBy,
			note:      o.Note,
			grantedAt: time.Unix(0, o.GrantedAtUnixNano).UTC(),
		}
	}
	return out
}

func stateToStore(state tenantState) store.SpendState {
	out := store.SpendState{
		Budgets:   make([]store.SpendBudget, 0, len(state.budgets)),
		Usage:     make([]store.SpendUsage, 0, len(state.usage)),
		Periods:   make([]store.SpendPeriod, 0),
		HighWater: make([]store.SpendHighWater, 0, len(state.highWater)),
		Holds:     make([]store.SpendHold, 0, len(state.holds)),
		Overrides: make([]store.SpendOverride, 0, len(state.overrides)),
	}
	for _, b := range state.budgets {
		out.Budgets = append(out.Budgets, store.SpendBudget{
			ID:        b.id,
			TenantID:  b.tenant,
			Scope:     b.scope,
			ScopeID:   b.scopeID,
			Period:    b.period,
			CapMicros: b.cap,
			WarnBPS:   b.warnBPS,
			WarnText:  b.warnText,
		})
	}
	for _, u := range state.usage {
		out.Usage = append(out.Usage, store.SpendUsage{
			TenantID:           u.ev.TenantID,
			EventID:            u.ev.EventID,
			TeamID:             u.ev.TeamID,
			UserID:             u.ev.UserID,
			EndpointID:         u.ev.EndpointID,
			HarnessID:          u.ev.HarnessID,
			Model:              u.ev.Model,
			SessionID:          u.ev.SessionID,
			Repo:               u.ev.Repo,
			InputTokens:        u.ev.InputTokens,
			OutputTokens:       u.ev.OutputTokens,
			CacheTokens:        u.ev.CacheTokens,
			OccurredAtUnixNano: u.ev.OccurredAt.UnixNano(),
			Metering:           string(u.ev.Metering),
			CostMicros:         u.cost,
			Priced:             u.priced,
			Unmetered:          u.unmetered,
		})
	}
	for budgetID, periods := range state.periods {
		for start, st := range periods {
			out.Periods = append(out.Periods, store.SpendPeriod{
				TenantID:            tenantOfBudget(state, budgetID),
				BudgetID:            budgetID,
				PeriodStartUnixNano: start,
				Warned:              st.warned,
				HoldID:              st.holdID,
			})
		}
	}
	for id, ns := range state.highWater {
		if !state.highSet[id] {
			continue
		}
		out.HighWater = append(out.HighWater, store.SpendHighWater{
			TenantID:            tenantOfBudget(state, id),
			BudgetID:            id,
			PeriodStartUnixNano: ns,
		})
	}
	for _, h := range state.holds {
		out.Holds = append(out.Holds, store.SpendHold{
			ID:                  h.id,
			TenantID:            h.tenantID,
			BudgetID:            h.budgetID,
			PeriodStartUnixNano: h.periodStart.UnixNano(),
		})
	}
	for _, o := range state.overrides {
		out.Overrides = append(out.Overrides, store.SpendOverride{
			ID:                  o.id,
			TenantID:            o.tenantID,
			BudgetID:            o.budgetID,
			PeriodStartUnixNano: o.start.UnixNano(),
			PeriodEndUnixNano:   o.end.UnixNano(),
			GrantedBy:           o.grantedBy,
			Note:                o.note,
			GrantedAtUnixNano:   o.grantedAt.UnixNano(),
		})
	}
	return out
}

func tenantOfBudget(state tenantState, budgetID string) string {
	if b, ok := state.budgets[budgetID]; ok {
		return b.tenant
	}
	return ""
}

func (s *Service) withTenant(ctx context.Context, tenantID string, fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.backend == nil {
		return fn()
	}
	return s.backend.withTenant(ctx, tenantID, func(ctx context.Context, tx ledgerTx) error {
		state, err := tx.load(ctx)
		if err != nil {
			return err
		}
		s.replaceTenant(tenantID, state)
		before := s.tenantSnapshot(tenantID)
		var events []AuditEvent
		s.capture = &events
		fnErr := fn()
		s.capture = nil
		if fnErr != nil {
			s.replaceTenant(tenantID, before)
			return fnErr
		}
		after := s.tenantSnapshot(tenantID)
		if err := tx.commit(ctx, before, after, events); err != nil {
			s.replaceTenant(tenantID, before)
			return err
		}
		return nil
	})
}

func (s *Service) emitEvents(ctx context.Context, events []AuditEvent) error {
	if s.capture != nil {
		*s.capture = append(*s.capture, events...)
		return nil
	}
	return s.emit.Emit(ctx, events)
}

func (s *Service) tenantSnapshot(tenantID string) tenantState {
	out := tenantState{
		budgets:   map[string]storedBudget{},
		usage:     map[string]storedUsage{},
		periods:   map[string]map[int64]periodState{},
		highWater: map[string]int64{},
		highSet:   map[string]bool{},
		holds:     map[string]storedHold{},
		overrides: map[string]storedOverride{},
	}
	for id, b := range s.budgets {
		if b.tenant != tenantID {
			continue
		}
		out.budgets[id] = b
		if m := s.periods[id]; len(m) > 0 {
			out.periods[id] = cloneMap(m)
		}
		if s.highSet[id] {
			out.highSet[id] = true
			out.highWater[id] = s.highWater[id]
		}
	}
	for key, rec := range s.usage {
		if rec.ev.TenantID == tenantID {
			out.usage[key] = rec
		}
	}
	for id, h := range s.holds {
		if h.tenantID == tenantID {
			out.holds[id] = h
		}
	}
	for key, o := range s.overrides {
		if o.tenantID == tenantID {
			out.overrides[key] = o
		}
	}
	return out
}

func (s *Service) replaceTenant(tenantID string, state tenantState) {
	for id, b := range s.budgets {
		if b.tenant == tenantID {
			delete(s.budgets, id)
			delete(s.periods, id)
			delete(s.highWater, id)
			delete(s.highSet, id)
		}
	}
	for key, rec := range s.usage {
		if rec.ev.TenantID == tenantID {
			delete(s.usage, key)
		}
	}
	for id, h := range s.holds {
		if h.tenantID == tenantID {
			delete(s.holds, id)
		}
	}
	for key, o := range s.overrides {
		if o.tenantID == tenantID {
			delete(s.overrides, key)
		}
	}
	for id, b := range state.budgets {
		s.budgets[id] = b
	}
	for key, rec := range state.usage {
		s.usage[key] = rec
	}
	for id, m := range state.periods {
		if len(m) > 0 {
			s.periods[id] = cloneMap(m)
		}
	}
	for id, ns := range state.highWater {
		s.highWater[id] = ns
	}
	for id, set := range state.highSet {
		s.highSet[id] = set
	}
	for id, h := range state.holds {
		s.holds[id] = h
	}
	for key, o := range state.overrides {
		s.overrides[key] = o
	}
}
