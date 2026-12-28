package spend

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SYLoop/agent-governance/contracts/harness"
	contract "github.com/SYLoop/agent-governance/contracts/spend"
	"github.com/SYLoop/agent-governance/observability"
	"go.opentelemetry.io/otel/attribute"
)

// Scope values select which usage a budget sums.
const (
	ScopeTenant   = "tenant"
	ScopeTeam     = "team"
	ScopeUser     = "user"
	ScopeEndpoint = "endpoint"
	ScopeHarness  = "harness"
	ScopeModel    = "model"
	ScopeRepo     = "repo"
	ScopeSession  = "session"
)

// Group values select a rollup dimension.
const (
	GroupUser     = "user"
	GroupTeam     = "team"
	GroupEndpoint = "endpoint"
	GroupHarness  = "harness"
	GroupModel    = "model"
	GroupRepo     = "repo"
	GroupSession  = "session"
)

// DefaultWarnPercent is the warning line when a budget omits one.
const DefaultWarnPercent = "80"

// Budget is a stored cap. Amounts are USD decimals with six fractional digits.
type Budget struct {
	ID          string `json:"id"`
	TenantID    string `json:"tenant_id"`
	Scope       string `json:"scope"`
	ScopeID     string `json:"scope_id,omitempty"`
	Period      string `json:"period"`
	CapUSD      string `json:"cap_usd"`
	WarnPercent string `json:"warn_percent"`
}

// NewBudget is the input to CreateBudget. ID is optional.
type NewBudget struct {
	ID          string `json:"id,omitempty"`
	TenantID    string `json:"tenant_id"`
	Scope       string `json:"scope"`
	ScopeID     string `json:"scope_id,omitempty"`
	Period      string `json:"period"`
	CapUSD      string `json:"cap_usd"`
	WarnPercent string `json:"warn_percent,omitempty"`
}

// IngestResult is the outcome of one usage report.
type IngestResult struct {
	Duplicate bool              `json:"duplicate"`
	CostUSD   string            `json:"cost_usd"`
	Metering  contract.Metering `json:"metering"`
	Priced    bool              `json:"priced"`
	Unmetered bool              `json:"unmetered"`
	HarnessID string            `json:"harness_id"`
}

// NewOverride lifts a hold for the period that contains At.
type NewOverride struct {
	ID        string    `json:"id,omitempty"`
	TenantID  string    `json:"tenant_id"`
	BudgetID  string    `json:"budget_id"`
	At        time.Time `json:"at"`
	GrantedBy string    `json:"granted_by"`
	Note      string    `json:"note,omitempty"`
}

// Override is the stored approval that lets new actions proceed while a hold
// is active. It expires when the budget period ends.
type Override struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"tenant_id"`
	BudgetID    string    `json:"budget_id"`
	PeriodStart time.Time `json:"period_start"`
	PeriodEnd   time.Time `json:"period_end"`
	GrantedBy   string    `json:"granted_by"`
	Note        string    `json:"note,omitempty"`
	GrantedAt   time.Time `json:"granted_at"`
}

// RollupQuery selects usage for one tenant in [From, To).
type RollupQuery struct {
	TenantID string
	Group    string
	From     time.Time
	To       time.Time
}

// RollupRow is one grouped total. CostUSD is priced API-key usage only.
// Unmetered token columns are subscription-seat usage and are not in CostUSD.
type RollupRow struct {
	Key                   string `json:"key"`
	InputTokens           int64  `json:"input_tokens"`
	OutputTokens          int64  `json:"output_tokens"`
	CacheTokens           int64  `json:"cache_tokens"`
	CostUSD               string `json:"cost_usd"`
	APIKeyEvents          int64  `json:"api_key_events"`
	UnmeteredEvents       int64  `json:"unmetered_events"`
	UnmeteredInputTokens  int64  `json:"unmetered_input_tokens"`
	UnmeteredOutputTokens int64  `json:"unmetered_output_tokens"`
	UnmeteredCacheTokens  int64  `json:"unmetered_cache_tokens"`
}

type storedBudget struct {
	id       string
	tenant   string
	scope    string
	scopeID  string
	period   string
	cap      int64
	warnBPS  int64
	warnText string
}

type storedUsage struct {
	ev        contract.UsageEvent
	cost      int64
	priced    bool
	unmetered bool
}

type periodState struct {
	warned bool
	holdID string
}

type storedHold struct {
	id          string
	budgetID    string
	tenantID    string
	periodStart time.Time
}

type storedOverride struct {
	id        string
	tenantID  string
	budgetID  string
	start     time.Time
	end       time.Time
	grantedBy string
	note      string
	grantedAt time.Time
}

type snapshot struct {
	budgets   map[string]storedBudget
	usage     map[string]storedUsage
	periods   map[string]map[int64]periodState
	highWater map[string]int64
	highSet   map[string]bool
	holds     map[string]storedHold
	overrides map[string]storedOverride
}

// Service is a spend ledger. It is safe for concurrent use.
// It implements contracts/spend.Recorder and Reader. Its maps hold the current
// tenant snapshots; NewWithStore makes each mutation transactional against
// PostgreSQL.
type Service struct {
	mu        sync.Mutex
	table     Table
	emit      AuditEmitter
	backend   ledgerBackend
	capture   *[]AuditEvent
	budgets   map[string]storedBudget
	usage     map[string]storedUsage
	periods   map[string]map[int64]periodState
	highWater map[string]int64
	highSet   map[string]bool
	holds     map[string]storedHold
	overrides map[string]storedOverride
}

var (
	_ contract.Recorder = (*Service)(nil)
	_ contract.Reader   = (*Service)(nil)
)

// New returns a ledger that prices API-key usage with table and emits audit
// batches to emitter. A nil emitter is replaced with NopEmitter.
func New(table Table, emitter AuditEmitter) (*Service, error) {
	if emitter == nil {
		emitter = NopEmitter{}
	}
	if table.models == nil {
		table.models = map[string]Rate{}
	}
	return &Service{
		table:     table,
		emit:      emitter,
		budgets:   map[string]storedBudget{},
		usage:     map[string]storedUsage{},
		periods:   map[string]map[int64]periodState{},
		highWater: map[string]int64{},
		highSet:   map[string]bool{},
		holds:     map[string]storedHold{},
		overrides: map[string]storedOverride{},
	}, nil
}

// CreateBudget stores a cap for one tenant scope.
func (s *Service) CreateBudget(ctx context.Context, in NewBudget) (Budget, error) {
	stored, err := normalizeBudget(in)
	if err != nil {
		return Budget{}, err
	}
	var out Budget
	err = s.withTenant(ctx, stored.tenant, func() error {
		if stored.id == "" {
			stored.id, err = newID()
			if err != nil {
				return err
			}
		}
		if _, exists := s.budgets[stored.id]; exists {
			return fmt.Errorf("%w: budget id %s", ErrConflict, stored.id)
		}
		snap := s.clone()
		s.budgets[stored.id] = stored
		event := AuditEvent{
			TenantID: stored.tenant,
			At:       time.Now().UTC(),
			Actor:    auditActor,
			Action:   ActionBudgetCreated,
			Target:   stored.id,
			Payload: map[string]string{
				"budget_id":    stored.id,
				"scope":        stored.scope,
				"scope_id":     stored.scopeID,
				"period":       stored.period,
				"cap_usd":      FormatUSD(stored.cap),
				"warn_percent": stored.warnText,
			},
		}
		if err := s.emitEvents(ctx, []AuditEvent{event}); err != nil {
			s.restore(snap)
			return err
		}
		out = budgetView(stored)
		return nil
	})
	if err != nil {
		return Budget{}, err
	}
	return out, nil
}

// BudgetPatch changes the cap on an existing budget. Scope, scope id, and
// period stay as they were. An empty WarnPercent keeps the stored warning line.
type BudgetPatch struct {
	TenantID    string `json:"tenant_id"`
	CapUSD      string `json:"cap_usd"`
	WarnPercent string `json:"warn_percent,omitempty"`
}

// UpdateBudget replaces the cap (and, when set, the warning percent) of one
// budget. Decisions use the new cap on the next check. A tenant that does
// not own the id is reported as not found.
func (s *Service) UpdateBudget(ctx context.Context, id string, in BudgetPatch) (Budget, error) {
	if err := ctx.Err(); err != nil {
		return Budget{}, err
	}
	if strings.TrimSpace(in.TenantID) == "" {
		return Budget{}, fmt.Errorf("%w: tenant_id is required", ErrValidation)
	}
	if strings.TrimSpace(id) == "" {
		return Budget{}, fmt.Errorf("%w: budget id is required", ErrValidation)
	}
	capMicros, err := ParseUSDToMicros(in.CapUSD)
	if err != nil {
		return Budget{}, err
	}
	if capMicros <= 0 {
		return Budget{}, fmt.Errorf("%w: cap_usd must be positive", ErrValidation)
	}
	var out Budget
	err = s.withTenant(ctx, in.TenantID, func() error {
		b, ok := s.budgets[id]
		if !ok || b.tenant != in.TenantID {
			return ErrNotFound
		}
		warnText := strings.TrimSpace(in.WarnPercent)
		warnBPS := b.warnBPS
		if warnText == "" {
			warnText = b.warnText
		} else {
			var err error
			warnBPS, err = parsePercentToBPS(warnText)
			if err != nil {
				return err
			}
			if warnBPS <= 0 || warnBPS >= 10000 {
				return fmt.Errorf("%w: warn_percent must be between 0 and 100", ErrValidation)
			}
			warnText = formatPercent(warnBPS)
		}
		snap := s.clone()
		b.cap = capMicros
		b.warnBPS = warnBPS
		b.warnText = warnText
		s.budgets[id] = b
		event := AuditEvent{
			TenantID: b.tenant,
			At:       time.Now().UTC(),
			Actor:    auditActor,
			Action:   ActionBudgetUpdated,
			Target:   b.id,
			Payload: map[string]string{
				"budget_id":    b.id,
				"scope":        b.scope,
				"scope_id":     b.scopeID,
				"period":       b.period,
				"cap_usd":      FormatUSD(b.cap),
				"warn_percent": b.warnText,
			},
		}
		if err := s.emitEvents(ctx, []AuditEvent{event}); err != nil {
			s.restore(snap)
			return err
		}
		out = budgetView(b)
		return nil
	})
	if err != nil {
		return Budget{}, err
	}
	return out, nil
}

// GetBudget returns one budget. A non-empty tenantID that does not own it
// is reported as not found.
func (s *Service) GetBudget(ctx context.Context, tenantID, id string) (Budget, error) {
	if tenantID == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		b, ok := s.budgets[id]
		if !ok {
			return Budget{}, ErrNotFound
		}
		return budgetView(b), nil
	}
	var out Budget
	err := s.withTenant(ctx, tenantID, func() error {
		b, ok := s.budgets[id]
		if !ok || b.tenant != tenantID {
			return ErrNotFound
		}
		out = budgetView(b)
		return nil
	})
	if err != nil {
		return Budget{}, err
	}
	return out, nil
}

// ListBudgets returns the tenant's budgets in id order.
func (s *Service) ListBudgets(ctx context.Context, tenantID string) ([]Budget, error) {
	if strings.TrimSpace(tenantID) == "" {
		return nil, fmt.Errorf("%w: tenant_id is required", ErrValidation)
	}
	var out []Budget
	err := s.withTenant(ctx, tenantID, func() error {
		out = make([]Budget, 0)
		for _, b := range s.budgets {
			if b.tenant == tenantID {
				out = append(out, budgetView(b))
			}
		}
		slices.SortFunc(out, func(a, b Budget) int {
			return strings.Compare(a.ID, b.ID)
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// Ingest records one usage event. A repeated event id with the same payload
// is a duplicate and does not change spend. A repeated id with a different
// payload returns ErrConflict. API-key usage for a model that is not in the
// pricing table returns ErrUnpriced and is not stored.
func (s *Service) Ingest(ctx context.Context, ev contract.UsageEvent) (IngestResult, error) {
	ctx, span := observability.Start(ctx, "spend.ingest", attribute.String("governance.component", "spend"))
	defer span.End()
	ev, err := canonicalize(ev)
	if err != nil {
		span.RecordError(err)
		return IngestResult{}, err
	}
	var got IngestResult
	err = s.withTenant(ctx, ev.TenantID, func() error {
		var err error
		got, err = s.ingestLocked(ctx, ev, 0, false)
		return err
	})
	if err != nil {
		span.RecordError(err)
		return IngestResult{}, err
	}
	recordSpend(ctx, got)
	observability.Info(ctx, "spend ingest", "priced", got.Priced, "duplicate", got.Duplicate)
	return got, nil
}

// Record implements contracts/spend.Recorder. An endpoint event with the same
// payload is stored once. Metered events with AmountUSD use that amount.
// Metered events without an amount are priced from the operator table.
// Unmetered events must leave AmountUSD empty. A known harness family or
// alias is canonicalized; any other harness instance id is kept as given.
func (s *Service) Record(ctx context.Context, ev contract.Event) error {
	usage, preset, usePreset, err := usageFromEvent(ev)
	if err != nil {
		return err
	}
	return s.withTenant(ctx, usage.TenantID, func() error {
		_, err := s.ingestLocked(ctx, usage, preset, usePreset)
		return err
	})
}

// Status implements contracts/spend.Reader for the UTC period that contains
// the current time. State is the cap position before any override.
func (s *Service) Status(ctx context.Context, tenantID, scope, scopeID, period string) (contract.Status, error) {
	if err := ctx.Err(); err != nil {
		return contract.Status{}, err
	}
	if strings.TrimSpace(tenantID) == "" {
		return contract.Status{}, fmt.Errorf("%w: tenant_id is required", ErrValidation)
	}
	now := time.Now().UTC()
	if _, _, err := PeriodWindow(period, now); err != nil {
		return contract.Status{}, err
	}
	var best contract.Status
	err := s.withTenant(ctx, tenantID, func() error {
		var (
			found  bool
			bestID string
			rank   = -1
		)
		for _, b := range s.budgets {
			if b.tenant != tenantID || b.scope != scope || b.scopeID != scopeID || b.period != period {
				continue
			}
			start, end, err := PeriodWindow(period, now)
			if err != nil {
				return err
			}
			spent, metered := s.spendMeta(b, start, end)
			action, _ := classify(spent, b.cap, b.warnBPS, false)
			state := contract.StateOK
			switch action {
			case contract.DecisionHold:
				state = contract.StateHold
			case contract.DecisionWarn:
				state = contract.StateWarn
			}
			status := contract.Status{
				Scope:    b.scope,
				ScopeID:  b.scopeID,
				Period:   b.period,
				CapUSD:   FormatUSD(b.cap),
				SpentUSD: FormatUSD(spent),
				WarnPct:  int(b.warnBPS / 100),
				State:    state,
				Metered:  metered,
			}
			r := rankOfState(state)
			if !found || r > rank || (r == rank && b.id < bestID) {
				found = true
				best = status
				bestID = b.id
				rank = r
			}
		}
		if !found {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return contract.Status{}, err
	}
	return best, nil
}

func (s *Service) ingestLocked(ctx context.Context, ev contract.UsageEvent, preset int64, usePreset bool) (IngestResult, error) {
	key := usageKey(ev.TenantID, ev.EventID)
	if prev, exists := s.usage[key]; exists {
		if prev.ev.SamePayload(ev) {
			return ingestView(prev, true), nil
		}
		return IngestResult{}, ErrConflict
	}
	var (
		rec storedUsage
		err error
	)
	if usePreset {
		rec = storedUsage{ev: ev, cost: preset, priced: true}
	} else {
		rec, err = s.price(ev)
		if err != nil {
			return IngestResult{}, err
		}
	}
	snap := s.clone()
	s.usage[key] = rec
	events, err := s.observe(ev, true)
	if err != nil {
		s.restore(snap)
		return IngestResult{}, err
	}
	if err := s.emitEvents(ctx, events); err != nil {
		s.restore(snap)
		return IngestResult{}, err
	}
	return ingestView(rec, false), nil
}

func usageFromEvent(ev contract.Event) (contract.UsageEvent, int64, bool, error) {
	if strings.TrimSpace(ev.TenantID) == "" || strings.TrimSpace(ev.TenantID) != ev.TenantID {
		return contract.UsageEvent{}, 0, false, fmt.Errorf("%w: tenant_id is required", ErrValidation)
	}
	if ev.TokensIn < 0 || ev.TokensOut < 0 || ev.CacheTokens < 0 {
		return contract.UsageEvent{}, 0, false, fmt.Errorf("%w: tokens must be >= 0", ErrValidation)
	}
	if ev.AtUnixNano == 0 {
		return contract.UsageEvent{}, 0, false, fmt.Errorf("%w: at_unix_nano is required", ErrValidation)
	}
	harnessID := ev.HarnessInstanceID
	if family, ok := harness.LookupUsage(harnessID); ok {
		harnessID = family.ID
	}
	metering := contract.MeteringAPIKey
	var preset int64
	usePreset := false
	if !ev.Metered {
		if strings.TrimSpace(ev.AmountUSD) != "" {
			return contract.UsageEvent{}, 0, false, fmt.Errorf("%w: unmetered amount must be empty", ErrValidation)
		}
		metering = contract.MeteringUnmetered
	} else if strings.TrimSpace(ev.AmountUSD) != "" {
		micros, err := ParseUSDToMicros(ev.AmountUSD)
		if err != nil {
			return contract.UsageEvent{}, 0, false, err
		}
		preset = micros
		usePreset = true
	}
	usage := contract.UsageEvent{
		TenantID:     ev.TenantID,
		UserID:       ev.UserID,
		EndpointID:   ev.EndpointID,
		HarnessID:    harnessID,
		Model:        ev.Model,
		SessionID:    ev.SessionID,
		Repo:         ev.Repo,
		InputTokens:  ev.TokensIn,
		OutputTokens: ev.TokensOut,
		CacheTokens:  ev.CacheTokens,
		OccurredAt:   time.Unix(0, ev.AtUnixNano).UTC(),
		Metering:     metering,
	}
	usage.EventID = recordID(usage, ev.AmountUSD, ev.Metered)
	return usage, preset, usePreset, nil
}

func recordID(ev contract.UsageEvent, amount string, metered bool) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		ev.TenantID,
		ev.UserID,
		ev.EndpointID,
		ev.HarnessID,
		ev.SessionID,
		ev.Repo,
		ev.Model,
		strconv.FormatInt(ev.InputTokens, 10),
		strconv.FormatInt(ev.OutputTokens, 10),
		strconv.FormatInt(ev.CacheTokens, 10),
		amount,
		strconv.FormatBool(metered),
		strconv.FormatInt(ev.OccurredAt.UnixNano(), 10),
	}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func rankOfState(state contract.State) int {
	switch state {
	case contract.StateHold:
		return 2
	case contract.StateWarn:
		return 1
	default:
		return 0
	}
}

// Decide reports whether a new agent action may proceed. It also opens a new
// budget period when At has crossed a boundary, and it places a warning or
// hold that an earlier ingest could not see (for example a budget created
// after the usage landed).
func (s *Service) Decide(ctx context.Context, q contract.DecisionQuery) (contract.Decision, error) {
	ctx, span := observability.Start(ctx, "spend.decide", attribute.String("governance.component", "spend"))
	defer span.End()
	if err := q.Validate(); err != nil {
		span.RecordError(err)
		observability.RecordSpendDecision(ctx, "error")
		return contract.Decision{}, err
	}
	if q.HarnessID != "" {
		family, ok := harness.LookupUsage(q.HarnessID)
		if !ok {
			return contract.Decision{}, &contract.ValidationError{Field: "harness_id", Msg: "unknown harness"}
		}
		q.HarnessID = family.ID
	}
	q.At = q.At.UTC()
	probe := contract.UsageEvent{
		TenantID:   q.TenantID,
		TeamID:     q.TeamID,
		UserID:     q.UserID,
		EndpointID: q.EndpointID,
		HarnessID:  q.HarnessID,
		Model:      q.Model,
		Repo:       q.Repo,
		SessionID:  q.SessionID,
		OccurredAt: q.At,
	}
	var d contract.Decision
	err := s.withTenant(ctx, q.TenantID, func() error {
		snap := s.clone()
		events, err := s.observe(probe, false)
		if err != nil {
			s.restore(snap)
			return err
		}
		if len(events) > 0 {
			if err := s.emitEvents(ctx, events); err != nil {
				s.restore(snap)
				return err
			}
		}
		d = s.decision(q, probe)
		return nil
	})
	if err != nil {
		span.RecordError(err)
		observability.RecordSpendDecision(ctx, "error")
		return contract.Decision{}, err
	}
	span.SetAttributes(attribute.String("spend.action", string(d.Action)))
	observability.RecordSpendDecision(ctx, string(d.Action))
	observability.Info(ctx, "spend decision", "action", string(d.Action))
	return d, nil
}

// GrantOverride lifts the hold on a budget for the period containing At.
// The budget must belong to TenantID.
func (s *Service) GrantOverride(ctx context.Context, in NewOverride) (Override, error) {
	if strings.TrimSpace(in.TenantID) == "" || strings.TrimSpace(in.BudgetID) == "" {
		return Override{}, fmt.Errorf("%w: tenant_id and budget_id are required", ErrValidation)
	}
	if strings.TrimSpace(in.GrantedBy) == "" {
		return Override{}, fmt.Errorf("%w: granted_by is required", ErrValidation)
	}
	if in.At.IsZero() {
		return Override{}, fmt.Errorf("%w: at is required", ErrValidation)
	}
	var out Override
	err := s.withTenant(ctx, in.TenantID, func() error {
		b, ok := s.budgets[in.BudgetID]
		if !ok || b.tenant != in.TenantID {
			return ErrNotFound
		}
		start, end, err := PeriodWindow(b.period, in.At)
		if err != nil {
			return err
		}
		key := overrideKey(b.id, start)
		if prev, exists := s.overrides[key]; exists {
			out = overrideView(prev)
			return nil
		}
		id := in.ID
		if id == "" {
			id, err = newID()
			if err != nil {
				return err
			}
		}
		ov := storedOverride{
			id:        id,
			tenantID:  b.tenant,
			budgetID:  b.id,
			start:     start,
			end:       end,
			grantedBy: in.GrantedBy,
			note:      in.Note,
			grantedAt: in.At.UTC(),
		}
		snap := s.clone()
		s.overrides[key] = ov
		event := AuditEvent{
			TenantID: b.tenant,
			At:       ov.grantedAt,
			Actor:    in.GrantedBy,
			Action:   ActionOverrideGranted,
			Target:   ov.id,
			Payload: map[string]string{
				"override_id":  ov.id,
				"budget_id":    b.id,
				"period_start": start.Format(time.RFC3339Nano),
				"period_end":   end.Format(time.RFC3339Nano),
				"granted_by":   in.GrantedBy,
			},
		}
		if err := s.emitEvents(ctx, []AuditEvent{event}); err != nil {
			s.restore(snap)
			return err
		}
		out = overrideView(ov)
		return nil
	})
	if err != nil {
		return Override{}, err
	}
	return out, nil
}

// Rollup sums usage for one tenant in [From, To).
func (s *Service) Rollup(ctx context.Context, q RollupQuery) ([]RollupRow, error) {
	if strings.TrimSpace(q.TenantID) == "" {
		return nil, fmt.Errorf("%w: tenant_id is required", ErrValidation)
	}
	if q.From.IsZero() || q.To.IsZero() || !q.From.Before(q.To) {
		return nil, fmt.Errorf("%w: from and to must be a non-empty range", ErrValidation)
	}
	if _, err := groupKey(q.Group, contract.UsageEvent{}); err != nil {
		return nil, err
	}
	var out []RollupRow
	err := s.withTenant(ctx, q.TenantID, func() error {
		acc := map[string]*rollupAcc{}
		for _, rec := range s.usage {
			if rec.ev.TenantID != q.TenantID {
				continue
			}
			if rec.ev.OccurredAt.Before(q.From) || !rec.ev.OccurredAt.Before(q.To) {
				continue
			}
			key, err := groupKey(q.Group, rec.ev)
			if err != nil {
				return err
			}
			row := acc[key]
			if row == nil {
				row = &rollupAcc{}
				acc[key] = row
			}
			row.input += rec.ev.InputTokens
			row.output += rec.ev.OutputTokens
			row.cache += rec.ev.CacheTokens
			if rec.priced {
				row.cost += rec.cost
				row.apiEvents++
			}
			if rec.unmetered {
				row.unmeteredEvents++
				row.unmeteredIn += rec.ev.InputTokens
				row.unmeteredOut += rec.ev.OutputTokens
				row.unmeteredCache += rec.ev.CacheTokens
			}
		}
		keys := make([]string, 0, len(acc))
		for key := range acc {
			keys = append(keys, key)
		}
		slices.Sort(keys)
		out = make([]RollupRow, 0, len(keys))
		for _, key := range keys {
			row := acc[key]
			out = append(out, RollupRow{
				Key:                   key,
				InputTokens:           row.input,
				OutputTokens:          row.output,
				CacheTokens:           row.cache,
				CostUSD:               FormatUSD(row.cost),
				APIKeyEvents:          row.apiEvents,
				UnmeteredEvents:       row.unmeteredEvents,
				UnmeteredInputTokens:  row.unmeteredIn,
				UnmeteredOutputTokens: row.unmeteredOut,
				UnmeteredCacheTokens:  row.unmeteredCache,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

type rollupAcc struct {
	input           int64
	output          int64
	cache           int64
	cost            int64
	apiEvents       int64
	unmeteredEvents int64
	unmeteredIn     int64
	unmeteredOut    int64
	unmeteredCache  int64
}

func (s *Service) price(ev contract.UsageEvent) (storedUsage, error) {
	rec := storedUsage{ev: ev}
	if ev.Metering == contract.MeteringUnmetered {
		rec.unmetered = true
		return rec, nil
	}
	cost, ok, err := s.table.Quote(ev.Model, ev.InputTokens, ev.OutputTokens, ev.CacheTokens)
	if err != nil {
		return storedUsage{}, err
	}
	if !ok {
		return storedUsage{}, fmt.Errorf("%w: %s", ErrUnpriced, ev.Model)
	}
	rec.cost = cost
	rec.priced = true
	return rec, nil
}

// observe updates period marks for budgets that match ev. includeUsage adds
// the usage-recorded event. The caller has already stored new usage.
func (s *Service) observe(ev contract.UsageEvent, includeUsage bool) ([]AuditEvent, error) {
	matched := s.matching(ev)
	var resets []AuditEvent
	var crossings []AuditEvent
	for _, b := range matched {
		reset, err := s.advance(b, ev.OccurredAt)
		if err != nil {
			return nil, err
		}
		if reset != nil {
			resets = append(resets, *reset)
		}
		crossed, err := s.cross(b, ev.OccurredAt)
		if err != nil {
			return nil, err
		}
		crossings = append(crossings, crossed...)
	}
	events := resets
	if includeUsage {
		events = append(events, usageEvent(s.usage[usageKey(ev.TenantID, ev.EventID)]))
	}
	events = append(events, crossings...)
	return events, nil
}

func (s *Service) advance(b storedBudget, at time.Time) (*AuditEvent, error) {
	start, end, err := PeriodWindow(b.period, at)
	if err != nil {
		return nil, err
	}
	key := start.UnixNano()
	var reset *AuditEvent
	if s.highSet[b.id] && key > s.highWater[b.id] {
		prev := time.Unix(0, s.highWater[b.id]).UTC()
		reset = &AuditEvent{
			TenantID: b.tenant,
			At:       at.UTC(),
			Actor:    auditActor,
			Action:   ActionPeriodReset,
			Target:   b.id,
			Payload: map[string]string{
				"budget_id":             b.id,
				"previous_period_start": prev.Format(time.RFC3339Nano),
				"period_start":          start.Format(time.RFC3339Nano),
				"period_end":            end.Format(time.RFC3339Nano),
			},
		}
	}
	if !s.highSet[b.id] || key > s.highWater[b.id] {
		s.highWater[b.id] = key
		s.highSet[b.id] = true
	}
	return reset, nil
}

func (s *Service) cross(b storedBudget, at time.Time) ([]AuditEvent, error) {
	start, end, err := PeriodWindow(b.period, at)
	if err != nil {
		return nil, err
	}
	key := start.UnixNano()
	st := s.period(b.id, key)
	spendMicros := s.spend(b, start, end)
	var out []AuditEvent
	if reachedWarn(spendMicros, b.cap, b.warnBPS) && !st.warned {
		st.warned = true
		s.periods[b.id][key] = st
		out = append(out, AuditEvent{
			TenantID: b.tenant,
			At:       at.UTC(),
			Actor:    auditActor,
			Action:   ActionBudgetWarning,
			Target:   b.id,
			Payload: map[string]string{
				"budget_id":    b.id,
				"scope":        b.scope,
				"scope_id":     b.scopeID,
				"period_start": start.Format(time.RFC3339Nano),
				"period_end":   end.Format(time.RFC3339Nano),
				"spend_usd":    FormatUSD(spendMicros),
				"cap_usd":      FormatUSD(b.cap),
				"warn_percent": b.warnText,
				"ratio":        formatRatio(spendMicros, b.cap),
			},
		})
	}
	if spendMicros >= b.cap && st.holdID == "" {
		id, err := newID()
		if err != nil {
			return nil, err
		}
		st.holdID = id
		s.periods[b.id][key] = st
		s.holds[id] = storedHold{
			id:          id,
			budgetID:    b.id,
			tenantID:    b.tenant,
			periodStart: start,
		}
		out = append(out, AuditEvent{
			TenantID: b.tenant,
			At:       at.UTC(),
			Actor:    auditActor,
			Action:   ActionBudgetHold,
			Target:   id,
			Payload: map[string]string{
				"budget_id":    b.id,
				"hold_id":      id,
				"scope":        b.scope,
				"scope_id":     b.scopeID,
				"period_start": start.Format(time.RFC3339Nano),
				"period_end":   end.Format(time.RFC3339Nano),
				"spend_usd":    FormatUSD(spendMicros),
				"cap_usd":      FormatUSD(b.cap),
				"ratio":        formatRatio(spendMicros, b.cap),
			},
		})
	}
	return out, nil
}

func (s *Service) decision(q contract.DecisionQuery, probe contract.UsageEvent) contract.Decision {
	matched := s.matching(probe)
	out := contract.Decision{
		At:      q.At,
		Budgets: make([]contract.BudgetStatus, 0, len(matched)),
	}
	if len(matched) == 0 {
		out.Action = contract.DecisionAllow
		out.Reason = contract.ReasonNoBudget
		return out
	}
	bestRank := 0
	bestReason := contract.ReasonUnderWarn
	sawOverride := false
	for _, b := range matched {
		start, end, err := PeriodWindow(b.period, q.At)
		if err != nil {
			continue
		}
		spendMicros := s.spend(b, start, end)
		st := s.period(b.id, start.UnixNano())
		ov, overridden := s.overrides[overrideKey(b.id, start)]
		action, reason := classify(spendMicros, b.cap, b.warnBPS, overridden)
		if reason == contract.ReasonOverride {
			sawOverride = true
		}
		if rank(action) > bestRank {
			bestRank = rank(action)
			bestReason = reason
		}
		status := contract.BudgetStatus{
			BudgetID:    b.id,
			Scope:       b.scope,
			ScopeID:     b.scopeID,
			Period:      b.period,
			PeriodStart: start,
			PeriodEnd:   end,
			SpendUSD:    FormatUSD(spendMicros),
			CapUSD:      FormatUSD(b.cap),
			Ratio:       formatRatio(spendMicros, b.cap),
			Action:      action,
			HoldID:      st.holdID,
		}
		if overridden {
			status.Overridden = true
			status.OverrideID = ov.id
		}
		out.Budgets = append(out.Budgets, status)
	}
	out.Action = actionFromRank(bestRank)
	out.Reason = bestReason
	if out.Action == contract.DecisionAllow && sawOverride {
		out.Reason = contract.ReasonOverride
	}
	return out
}

func (s *Service) spend(b storedBudget, start, end time.Time) int64 {
	spent, _ := s.spendMeta(b, start, end)
	return spent
}

func (s *Service) spendMeta(b storedBudget, start, end time.Time) (int64, bool) {
	var sum int64
	metered := false
	for _, rec := range s.usage {
		if rec.ev.TenantID != b.tenant {
			continue
		}
		if rec.ev.OccurredAt.Before(start) || !rec.ev.OccurredAt.Before(end) {
			continue
		}
		if !matches(b, rec.ev) {
			continue
		}
		if rec.priced {
			sum += rec.cost
			metered = true
		}
	}
	return sum, metered
}

func (s *Service) matching(ev contract.UsageEvent) []storedBudget {
	out := make([]storedBudget, 0)
	for _, b := range s.budgets {
		if matches(b, ev) {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(a, b storedBudget) int {
		return strings.Compare(a.id, b.id)
	})
	return out
}

func (s *Service) period(budgetID string, key int64) periodState {
	m := s.periods[budgetID]
	if m == nil {
		m = map[int64]periodState{}
		s.periods[budgetID] = m
	}
	return m[key]
}

func matches(b storedBudget, ev contract.UsageEvent) bool {
	if b.tenant != ev.TenantID {
		return false
	}
	switch b.scope {
	case ScopeTenant:
		return true
	case ScopeTeam:
		return ev.TeamID != "" && ev.TeamID == b.scopeID
	case ScopeUser:
		return ev.UserID != "" && ev.UserID == b.scopeID
	case ScopeEndpoint:
		return ev.EndpointID != "" && ev.EndpointID == b.scopeID
	case ScopeHarness:
		return ev.HarnessID != "" && ev.HarnessID == b.scopeID
	case ScopeModel:
		return ev.Model != "" && ev.Model == b.scopeID
	case ScopeRepo:
		return ev.Repo != "" && ev.Repo == b.scopeID
	case ScopeSession:
		return ev.SessionID != "" && ev.SessionID == b.scopeID
	default:
		return false
	}
}

func classify(spendMicros, cap, warnBPS int64, overridden bool) (contract.DecisionAction, string) {
	if cap > 0 && spendMicros >= cap {
		if overridden {
			return contract.DecisionAllow, contract.ReasonOverride
		}
		return contract.DecisionHold, contract.ReasonHold
	}
	if reachedWarn(spendMicros, cap, warnBPS) {
		return contract.DecisionWarn, contract.ReasonWarn
	}
	return contract.DecisionAllow, contract.ReasonUnderWarn
}

func rank(action contract.DecisionAction) int {
	switch action {
	case contract.DecisionHold:
		return 2
	case contract.DecisionWarn:
		return 1
	default:
		return 0
	}
}

func actionFromRank(rank int) contract.DecisionAction {
	switch rank {
	case 2:
		return contract.DecisionHold
	case 1:
		return contract.DecisionWarn
	default:
		return contract.DecisionAllow
	}
}

func canonicalize(ev contract.UsageEvent) (contract.UsageEvent, error) {
	if err := ev.Validate(); err != nil {
		return contract.UsageEvent{}, err
	}
	family, ok := harness.LookupUsage(ev.HarnessID)
	if !ok {
		return contract.UsageEvent{}, &contract.ValidationError{Field: "harness_id", Msg: "unknown harness"}
	}
	ev.HarnessID = family.ID
	ev.OccurredAt = ev.OccurredAt.UTC()
	return ev, nil
}

func normalizeBudget(in NewBudget) (storedBudget, error) {
	if strings.TrimSpace(in.TenantID) == "" {
		return storedBudget{}, fmt.Errorf("%w: tenant_id is required", ErrValidation)
	}
	switch in.Scope {
	case ScopeTenant, ScopeTeam, ScopeUser, ScopeEndpoint, ScopeHarness, ScopeModel, ScopeRepo, ScopeSession:
	default:
		return storedBudget{}, fmt.Errorf("%w: scope %q", ErrValidation, in.Scope)
	}
	scopeID := in.ScopeID
	if in.Scope == ScopeTenant {
		if scopeID != "" {
			return storedBudget{}, fmt.Errorf("%w: tenant scope has no scope_id", ErrValidation)
		}
	} else if strings.TrimSpace(scopeID) == "" {
		return storedBudget{}, fmt.Errorf("%w: scope_id is required", ErrValidation)
	}
	if in.Scope == ScopeHarness {
		family, ok := harness.LookupUsage(scopeID)
		if !ok {
			return storedBudget{}, &contract.ValidationError{Field: "scope_id", Msg: "unknown harness"}
		}
		scopeID = family.ID
	}
	if _, _, err := PeriodWindow(in.Period, time.Unix(0, 1).UTC()); err != nil {
		return storedBudget{}, err
	}
	capMicros, err := ParseUSDToMicros(in.CapUSD)
	if err != nil {
		return storedBudget{}, err
	}
	if capMicros <= 0 {
		return storedBudget{}, fmt.Errorf("%w: cap_usd must be positive", ErrValidation)
	}
	warnText := in.WarnPercent
	if strings.TrimSpace(warnText) == "" {
		warnText = DefaultWarnPercent
	}
	warnBPS, err := parsePercentToBPS(warnText)
	if err != nil {
		return storedBudget{}, err
	}
	if warnBPS <= 0 || warnBPS >= 10000 {
		return storedBudget{}, fmt.Errorf("%w: warn_percent must be between 0 and 100", ErrValidation)
	}
	return storedBudget{
		id:       in.ID,
		tenant:   in.TenantID,
		scope:    in.Scope,
		scopeID:  scopeID,
		period:   in.Period,
		cap:      capMicros,
		warnBPS:  warnBPS,
		warnText: formatPercent(warnBPS),
	}, nil
}

func budgetView(b storedBudget) Budget {
	return Budget{
		ID:          b.id,
		TenantID:    b.tenant,
		Scope:       b.scope,
		ScopeID:     b.scopeID,
		Period:      b.period,
		CapUSD:      FormatUSD(b.cap),
		WarnPercent: b.warnText,
	}
}

func ingestView(rec storedUsage, duplicate bool) IngestResult {
	return IngestResult{
		Duplicate: duplicate,
		CostUSD:   FormatUSD(rec.cost),
		Metering:  rec.ev.Metering,
		Priced:    rec.priced,
		Unmetered: rec.unmetered,
		HarnessID: rec.ev.HarnessID,
	}
}

func overrideView(ov storedOverride) Override {
	return Override{
		ID:          ov.id,
		TenantID:    ov.tenantID,
		BudgetID:    ov.budgetID,
		PeriodStart: ov.start,
		PeriodEnd:   ov.end,
		GrantedBy:   ov.grantedBy,
		Note:        ov.note,
		GrantedAt:   ov.grantedAt,
	}
}

func usageEvent(rec storedUsage) AuditEvent {
	ev := rec.ev
	return AuditEvent{
		TenantID: ev.TenantID,
		At:       ev.OccurredAt,
		Actor:    auditActor,
		Action:   ActionUsageRecorded,
		Target:   ev.EventID,
		Payload: map[string]string{
			"event_id":      ev.EventID,
			"user_id":       ev.UserID,
			"endpoint_id":   ev.EndpointID,
			"harness_id":    ev.HarnessID,
			"model":         ev.Model,
			"session_id":    ev.SessionID,
			"repo":          ev.Repo,
			"team_id":       ev.TeamID,
			"input_tokens":  strconv.FormatInt(ev.InputTokens, 10),
			"output_tokens": strconv.FormatInt(ev.OutputTokens, 10),
			"cache_tokens":  strconv.FormatInt(ev.CacheTokens, 10),
			"cost_usd":      FormatUSD(rec.cost),
			"metering":      string(ev.Metering),
			"priced":        strconv.FormatBool(rec.priced),
		},
	}
}

func groupKey(group string, ev contract.UsageEvent) (string, error) {
	switch group {
	case GroupUser:
		return ev.UserID, nil
	case GroupTeam:
		return ev.TeamID, nil
	case GroupEndpoint:
		return ev.EndpointID, nil
	case GroupHarness:
		return ev.HarnessID, nil
	case GroupModel:
		return ev.Model, nil
	case GroupRepo:
		return ev.Repo, nil
	case GroupSession:
		return ev.SessionID, nil
	default:
		return "", fmt.Errorf("%w: group %q", ErrValidation, group)
	}
}

func usageKey(tenantID, eventID string) string {
	return tenantID + "\x00" + eventID
}

func overrideKey(budgetID string, start time.Time) string {
	return budgetID + "\x00" + strconv.FormatInt(start.UnixNano(), 10)
}

func newID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func (s *Service) clone() snapshot {
	return snapshot{
		budgets:   cloneMap(s.budgets),
		usage:     cloneMap(s.usage),
		periods:   clonePeriods(s.periods),
		highWater: cloneMap(s.highWater),
		highSet:   cloneMap(s.highSet),
		holds:     cloneMap(s.holds),
		overrides: cloneMap(s.overrides),
	}
}

func (s *Service) restore(snap snapshot) {
	s.budgets = snap.budgets
	s.usage = snap.usage
	s.periods = snap.periods
	s.highWater = snap.highWater
	s.highSet = snap.highSet
	s.holds = snap.holds
	s.overrides = snap.overrides
}

func cloneMap[K comparable, V any](in map[K]V) map[K]V {
	out := make(map[K]V, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func clonePeriods(in map[string]map[int64]periodState) map[string]map[int64]periodState {
	out := make(map[string]map[int64]periodState, len(in))
	for id, states := range in {
		out[id] = cloneMap(states)
	}
	return out
}
