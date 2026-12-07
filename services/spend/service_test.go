package spend_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	contract "github.com/yansigit/agent-governance/contracts/spend"
	"github.com/yansigit/agent-governance/services/spend"
)

func testTable(t *testing.T) spend.Table {
	t.Helper()
	table, err := spend.ParsePricing([]byte(`{
	  "models": [{
	    "model": "example-fast",
	    "input_usd_per_mtok": "1.00",
	    "output_usd_per_mtok": "2.00",
	    "cache_usd_per_mtok": "0.10"
	  }]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	return table
}

type recorder struct {
	mu     sync.Mutex
	events []spend.AuditEvent
	failOn string
}

func (r *recorder) Emit(_ context.Context, events []spend.AuditEvent) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, ev := range events {
		if r.failOn != "" && ev.Action == r.failOn {
			return errors.New("sink rejected " + ev.Action)
		}
	}
	r.events = append(r.events, events...)
	return nil
}

func (r *recorder) snapshot() []spend.AuditEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]spend.AuditEvent, len(r.events))
	copy(out, r.events)
	return out
}

func (r *recorder) count(action string) int {
	n := 0
	for _, ev := range r.snapshot() {
		if ev.Action == action {
			n++
		}
	}
	return n
}

func newSvc(t *testing.T) (*spend.Service, *recorder) {
	t.Helper()
	rec := &recorder{}
	svc, err := spend.New(testTable(t), rec)
	if err != nil {
		t.Fatal(err)
	}
	return svc, rec
}

func at() time.Time {
	return time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
}

func usage(id, tenant string, tokens int64, when time.Time) contract.UsageEvent {
	return contract.UsageEvent{
		EventID:     id,
		TenantID:    tenant,
		TeamID:      "team-1",
		UserID:      "user-1",
		EndpointID:  "ep-1",
		HarnessID:   "claude-code",
		Model:       "example-fast",
		SessionID:   "sess-1",
		Repo:        "org/repo",
		InputTokens: tokens,
		OccurredAt:  when,
		Metering:    contract.MeteringAPIKey,
	}
}

func budgetUser(tenant, user, cap string) spend.NewBudget {
	return spend.NewBudget{
		TenantID:    tenant,
		Scope:       spend.ScopeUser,
		ScopeID:     user,
		Period:      spend.PeriodMonth,
		CapUSD:      cap,
		WarnPercent: "80",
	}
}

func mustBudget(t *testing.T, svc *spend.Service, in spend.NewBudget) spend.Budget {
	t.Helper()
	b, err := svc.CreateBudget(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustIngest(t *testing.T, svc *spend.Service, ev contract.UsageEvent) spend.IngestResult {
	t.Helper()
	got, err := svc.Ingest(context.Background(), ev)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func mustDecide(t *testing.T, svc *spend.Service, tenant, user string, when time.Time) contract.Decision {
	t.Helper()
	d, err := svc.Decide(context.Background(), contract.DecisionQuery{
		TenantID:   tenant,
		TeamID:     "team-1",
		UserID:     user,
		EndpointID: "ep-1",
		HarnessID:  "claude-code",
		Model:      "example-fast",
		Repo:       "org/repo",
		SessionID:  "sess-1",
		At:         when,
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestThresholdEdges(t *testing.T) {
	// Cap $0.010000. Input is $1/MTok, so one token costs one micro-dollar.
	// 7990 = 79.9%, 8000 = 80%, 9990 = 99.9%, 10000 = 100%, 10001 = over.
	cases := []struct {
		name   string
		tokens int64
		action contract.DecisionAction
		reason string
		warns  int
		holds  int
	}{
		{name: "79.9", tokens: 7990, action: contract.DecisionAllow, reason: contract.ReasonUnderWarn, warns: 0, holds: 0},
		{name: "80", tokens: 8000, action: contract.DecisionWarn, reason: contract.ReasonWarn, warns: 1, holds: 0},
		{name: "99.9", tokens: 9990, action: contract.DecisionWarn, reason: contract.ReasonWarn, warns: 1, holds: 0},
		{name: "100", tokens: 10000, action: contract.DecisionHold, reason: contract.ReasonHold, warns: 1, holds: 1},
		{name: "over", tokens: 10001, action: contract.DecisionHold, reason: contract.ReasonHold, warns: 1, holds: 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, rec := newSvc(t)
			mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.010000"))
			got := mustIngest(t, svc, usage("e1", "tenant-a", tc.tokens, at()))
			if got.Duplicate || !got.Priced {
				t.Fatalf("ingest %+v", got)
			}
			if got.CostUSD != fmtUSD(tc.tokens) {
				t.Fatalf("cost %s, want %s", got.CostUSD, fmtUSD(tc.tokens))
			}
			d := mustDecide(t, svc, "tenant-a", "user-1", at())
			if d.Action != tc.action || d.Reason != tc.reason {
				t.Fatalf("decision %s/%s, want %s/%s", d.Action, d.Reason, tc.action, tc.reason)
			}
			if len(d.Budgets) != 1 {
				t.Fatalf("budgets %+v", d.Budgets)
			}
			if tc.action == contract.DecisionHold && d.Budgets[0].HoldID == "" {
				t.Fatal("hold decision missing hold id")
			}
			if tc.action != contract.DecisionHold && d.Budgets[0].HoldID != "" {
				t.Fatalf("unexpected hold %s", d.Budgets[0].HoldID)
			}
			if rec.count(spend.ActionBudgetWarning) != tc.warns {
				t.Fatalf("warnings %d, want %d", rec.count(spend.ActionBudgetWarning), tc.warns)
			}
			if rec.count(spend.ActionBudgetHold) != tc.holds {
				t.Fatalf("holds %d, want %d", rec.count(spend.ActionBudgetHold), tc.holds)
			}
			// A second decision in the same period does not emit again.
			_ = mustDecide(t, svc, "tenant-a", "user-1", at())
			if rec.count(spend.ActionBudgetWarning) != tc.warns || rec.count(spend.ActionBudgetHold) != tc.holds {
				t.Fatal("threshold events emitted twice")
			}
		})
	}
}

func TestCrossingEmitsWarningOnceThenHoldOnce(t *testing.T) {
	svc, rec := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	mustIngest(t, svc, usage("a", "tenant-a", 7990, at()))
	if rec.count(spend.ActionBudgetWarning) != 0 {
		t.Fatal("warning before 80%")
	}
	mustIngest(t, svc, usage("b", "tenant-a", 10, at()))
	d := mustDecide(t, svc, "tenant-a", "user-1", at())
	if d.Action != contract.DecisionWarn {
		t.Fatalf("at 80%% got %s", d.Action)
	}
	mustIngest(t, svc, usage("c", "tenant-a", 1990, at()))
	if mustDecide(t, svc, "tenant-a", "user-1", at()).Action != contract.DecisionWarn {
		t.Fatal("99.9% should still warn")
	}
	mustIngest(t, svc, usage("d", "tenant-a", 10, at()))
	if mustDecide(t, svc, "tenant-a", "user-1", at()).Action != contract.DecisionHold {
		t.Fatal("100% should hold")
	}
	mustIngest(t, svc, usage("e", "tenant-a", 50, at()))
	if rec.count(spend.ActionBudgetWarning) != 1 || rec.count(spend.ActionBudgetHold) != 1 {
		t.Fatalf("warn=%d hold=%d", rec.count(spend.ActionBudgetWarning), rec.count(spend.ActionBudgetHold))
	}
	if rec.count(spend.ActionUsageRecorded) != 5 {
		t.Fatalf("usage events %d", rec.count(spend.ActionUsageRecorded))
	}
}

func TestJumpOverCapEmitsWarningAndHold(t *testing.T) {
	svc, rec := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	mustIngest(t, svc, usage("jump", "tenant-a", 15000, at()))
	d := mustDecide(t, svc, "tenant-a", "user-1", at())
	if d.Action != contract.DecisionHold {
		t.Fatalf("action %s", d.Action)
	}
	if rec.count(spend.ActionBudgetWarning) != 1 || rec.count(spend.ActionBudgetHold) != 1 {
		t.Fatalf("warn=%d hold=%d", rec.count(spend.ActionBudgetWarning), rec.count(spend.ActionBudgetHold))
	}
}

func TestDuplicateEventsAreIdempotent(t *testing.T) {
	svc, rec := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	ev := usage("same", "tenant-a", 8000, at())
	first := mustIngest(t, svc, ev)
	if first.Duplicate {
		t.Fatal("first ingest marked duplicate")
	}
	second := mustIngest(t, svc, ev)
	if !second.Duplicate || second.CostUSD != first.CostUSD {
		t.Fatalf("second %+v", second)
	}
	if rec.count(spend.ActionUsageRecorded) != 1 || rec.count(spend.ActionBudgetWarning) != 1 {
		t.Fatalf("events recorded=%d warn=%d", rec.count(spend.ActionUsageRecorded), rec.count(spend.ActionBudgetWarning))
	}
	ev.InputTokens = 1
	_, err := svc.Ingest(context.Background(), ev)
	if !errors.Is(err, spend.ErrConflict) {
		t.Fatalf("conflict err %v", err)
	}
	d := mustDecide(t, svc, "tenant-a", "user-1", at())
	if d.Action != contract.DecisionWarn {
		t.Fatalf("spend changed after conflict: %s %s", d.Action, d.Budgets[0].SpendUSD)
	}
}

func TestConcurrentIngestAndDuplicates(t *testing.T) {
	svc, rec := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "10"))
	const n = 50
	var wg sync.WaitGroup
	errCh := make(chan error, n*2)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ev := usage(fmt.Sprintf("c-%d", i), "tenant-a", 10, at())
			if _, err := svc.Ingest(context.Background(), ev); err != nil {
				errCh <- err
			}
		}(i)
	}
	dup := usage("dup", "tenant-a", 10, at())
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := svc.Ingest(context.Background(), dup); err != nil {
				errCh <- err
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	d := mustDecide(t, svc, "tenant-a", "user-1", at())
	// 50 unique * 10 + one duplicate counted once * 10 = 510 tokens = $0.000510
	if len(d.Budgets) != 1 || d.Budgets[0].SpendUSD != "0.000510" {
		t.Fatalf("spend %+v", d.Budgets)
	}
	if rec.count(spend.ActionUsageRecorded) != n+1 {
		t.Fatalf("recorded %d, want %d", rec.count(spend.ActionUsageRecorded), n+1)
	}
}

func TestConcurrentThresholdEmitsWarningOnce(t *testing.T) {
	svc, rec := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	mustIngest(t, svc, usage("base", "tenant-a", 7900, at()))
	const n = 30
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ev := usage(fmt.Sprintf("t-%d", i), "tenant-a", 10, at())
			if _, err := svc.Ingest(context.Background(), ev); err != nil {
				errCh <- err
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	// 7900 + 300 = 8200, still under the 10000 cap.
	d := mustDecide(t, svc, "tenant-a", "user-1", at())
	if d.Action != contract.DecisionWarn || d.Budgets[0].SpendUSD != "0.008200" {
		t.Fatalf("decision %+v", d)
	}
	if rec.count(spend.ActionBudgetWarning) != 1 {
		t.Fatalf("warnings %d", rec.count(spend.ActionBudgetWarning))
	}
	if rec.count(spend.ActionBudgetHold) != 0 {
		t.Fatal("hold emitted under cap")
	}
}

func TestPeriodRolloverResetsCap(t *testing.T) {
	svc, rec := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	dec := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
	feb := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	mustIngest(t, svc, usage("dec", "tenant-a", 10000, dec))
	if mustDecide(t, svc, "tenant-a", "user-1", dec).Action != contract.DecisionHold {
		t.Fatal("december should hold")
	}
	// Decision alone, with no February usage, opens the new period.
	opened := mustDecide(t, svc, "tenant-a", "user-1", feb)
	if opened.Action != contract.DecisionAllow || opened.Reason != contract.ReasonUnderWarn {
		t.Fatalf("february decision %+v", opened)
	}
	if opened.Budgets[0].SpendUSD != "0.000000" {
		t.Fatalf("february spend %s", opened.Budgets[0].SpendUSD)
	}
	if rec.count(spend.ActionPeriodReset) != 1 {
		t.Fatalf("resets %d", rec.count(spend.ActionPeriodReset))
	}
	_ = mustDecide(t, svc, "tenant-a", "user-1", feb)
	if rec.count(spend.ActionPeriodReset) != 1 {
		t.Fatal("reset emitted twice")
	}
	// A late December event still accounts in December and does not refill February.
	mustIngest(t, svc, usage("late", "tenant-a", 100, dec))
	if mustDecide(t, svc, "tenant-a", "user-1", dec).Action != contract.DecisionHold {
		t.Fatal("late december event left the old period")
	}
	if mustDecide(t, svc, "tenant-a", "user-1", feb).Budgets[0].SpendUSD != "0.000000" {
		t.Fatal("late event leaked into february")
	}
	mustIngest(t, svc, usage("feb", "tenant-a", 100, feb))
	after := mustDecide(t, svc, "tenant-a", "user-1", feb)
	if after.Action != contract.DecisionAllow || after.Budgets[0].SpendUSD != "0.000100" {
		t.Fatalf("february after ingest %+v", after)
	}
	if rec.count(spend.ActionPeriodReset) != 1 {
		t.Fatalf("resets after late event %d", rec.count(spend.ActionPeriodReset))
	}
}

func TestCrossTenantIsolation(t *testing.T) {
	svc, _ := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	mustBudget(t, svc, budgetUser("tenant-b", "user-1", "0.01"))
	ev := usage("shared-id", "tenant-a", 10000, at())
	mustIngest(t, svc, ev)
	ev.TenantID = "tenant-b"
	mustIngest(t, svc, ev)
	a := mustDecide(t, svc, "tenant-a", "user-1", at())
	b := mustDecide(t, svc, "tenant-b", "user-1", at())
	if a.Action != contract.DecisionHold || b.Action != contract.DecisionHold {
		t.Fatalf("a=%s b=%s", a.Action, b.Action)
	}
	// A third tenant with the same user id and no usage stays under the cap.
	mustBudget(t, svc, budgetUser("tenant-c", "user-1", "0.01"))
	c := mustDecide(t, svc, "tenant-c", "user-1", at())
	if c.Action != contract.DecisionAllow || c.Budgets[0].SpendUSD != "0.000000" {
		t.Fatalf("tenant-c %+v", c)
	}
	listed, err := svc.ListBudgets(context.Background(), "tenant-b")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].TenantID != "tenant-b" {
		t.Fatalf("list %+v", listed)
	}
	rows, err := svc.Rollup(context.Background(), spend.RollupQuery{
		TenantID: "tenant-a",
		Group:    spend.GroupUser,
		From:     time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		To:       time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Key != "user-1" || rows[0].CostUSD != "0.010000" || rows[0].InputTokens != 10000 {
		t.Fatalf("rollup %+v", rows)
	}
}

func TestScopesDimensionsAndAlias(t *testing.T) {
	svc, _ := newSvc(t)
	mustBudget(t, svc, spend.NewBudget{
		TenantID: "tenant-a", Scope: spend.ScopeHarness, ScopeID: "cursor",
		Period: spend.PeriodDay, CapUSD: "0.01", WarnPercent: "80",
	})
	mustBudget(t, svc, spend.NewBudget{
		TenantID: "tenant-a", Scope: spend.ScopeModel, ScopeID: "example-fast",
		Period: spend.PeriodDay, CapUSD: "1", WarnPercent: "80",
	})
	ev := usage("h1", "tenant-a", 8000, at())
	ev.HarnessID = "cursor"
	got := mustIngest(t, svc, ev)
	if got.HarnessID != "grok" {
		t.Fatalf("canonical harness %s", got.HarnessID)
	}
	// The harness budget is at 80%; the model budget is not.
	d, err := svc.Decide(context.Background(), contract.DecisionQuery{
		TenantID: "tenant-a", UserID: "user-1", EndpointID: "ep-1",
		HarnessID: "cursor", Model: "example-fast", At: at(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if d.Action != contract.DecisionWarn {
		t.Fatalf("action %s reason %s", d.Action, d.Reason)
	}
	var harnessSeen bool
	for _, b := range d.Budgets {
		if b.Scope == spend.ScopeHarness {
			harnessSeen = true
			if b.ScopeID != "grok" || b.Action != contract.DecisionWarn {
				t.Fatalf("harness budget %+v", b)
			}
		}
	}
	if !harnessSeen {
		t.Fatalf("harness budget missing: %+v", d.Budgets)
	}
	other, err := svc.Decide(context.Background(), contract.DecisionQuery{
		TenantID: "tenant-a", UserID: "user-2", EndpointID: "ep-2",
		HarnessID: "grok", Model: "example-fast", At: at(),
	})
	if err != nil {
		t.Fatal(err)
	}
	// user-2 did not spend, but the harness and model budgets are not per user.
	if other.Action != contract.DecisionWarn {
		t.Fatalf("shared harness budget did not apply to user-2: %+v", other)
	}
}

func TestUnmeteredDoesNotConsumeCapAndUnpricedIsRejected(t *testing.T) {
	svc, rec := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	ev := usage("sub", "tenant-a", 50000, at())
	ev.Metering = contract.MeteringUnmetered
	ev.Model = "seat-plan"
	got := mustIngest(t, svc, ev)
	if got.Priced || !got.Unmetered || got.CostUSD != "0.000000" {
		t.Fatalf("unmetered %+v", got)
	}
	d := mustDecide(t, svc, "tenant-a", "user-1", at())
	if d.Action != contract.DecisionAllow || d.Budgets[0].SpendUSD != "0.000000" {
		t.Fatalf("unmetered moved the cap: %+v", d)
	}
	rows, err := svc.Rollup(context.Background(), spend.RollupQuery{
		TenantID: "tenant-a",
		Group:    spend.GroupModel,
		From:     time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		To:       time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].UnmeteredEvents != 1 || rows[0].UnmeteredInputTokens != 50000 || rows[0].CostUSD != "0.000000" {
		t.Fatalf("rollup %+v", rows)
	}
	unknown := usage("priced-missing", "tenant-a", 10, at())
	unknown.Model = "no-such-model"
	if _, err := svc.Ingest(context.Background(), unknown); !errors.Is(err, spend.ErrUnpriced) {
		t.Fatalf("unpriced err %v", err)
	}
	if rec.count(spend.ActionUsageRecorded) != 1 {
		t.Fatalf("unpriced event was recorded, events=%d", rec.count(spend.ActionUsageRecorded))
	}
}

func TestOverrideLiftsHoldForThisPeriodOnly(t *testing.T) {
	svc, rec := newSvc(t)
	b := mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	mustIngest(t, svc, usage("full", "tenant-a", 10000, at()))
	if mustDecide(t, svc, "tenant-a", "user-1", at()).Action != contract.DecisionHold {
		t.Fatal("expected hold")
	}
	ov, err := svc.GrantOverride(context.Background(), spend.NewOverride{
		TenantID:  "tenant-a",
		BudgetID:  b.ID,
		At:        at(),
		GrantedBy: "admin-1",
		Note:      "approved through period end",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ov.ID == "" || ov.GrantedBy != "admin-1" {
		t.Fatalf("override %+v", ov)
	}
	lifted := mustDecide(t, svc, "tenant-a", "user-1", at())
	if lifted.Action != contract.DecisionAllow || lifted.Reason != contract.ReasonOverride {
		t.Fatalf("lifted %+v", lifted)
	}
	if !lifted.Budgets[0].Overridden || lifted.Budgets[0].OverrideID != ov.ID {
		t.Fatalf("budget status %+v", lifted.Budgets[0])
	}
	if rec.count(spend.ActionOverrideGranted) != 1 {
		t.Fatal("override was not audited")
	}
	// Another tenant cannot attach an override to this budget.
	if _, err := svc.GrantOverride(context.Background(), spend.NewOverride{
		TenantID: "tenant-b", BudgetID: b.ID, At: at(), GrantedBy: "admin-1",
	}); !errors.Is(err, spend.ErrNotFound) {
		t.Fatalf("cross-tenant override err %v", err)
	}
	feb := time.Date(2027, 2, 2, 0, 0, 0, 0, time.UTC)
	mustIngest(t, svc, usage("feb-full", "tenant-a", 10000, feb))
	next := mustDecide(t, svc, "tenant-a", "user-1", feb)
	if next.Action != contract.DecisionHold {
		t.Fatalf("january override applied in february: %+v", next)
	}
}

func TestMostRestrictiveBudgetWins(t *testing.T) {
	svc, _ := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "1"))
	mustBudget(t, svc, spend.NewBudget{
		TenantID: "tenant-a", Scope: spend.ScopeTenant, Period: spend.PeriodMonth,
		CapUSD: "0.01", WarnPercent: "80",
	})
	mustIngest(t, svc, usage("t", "tenant-a", 10000, at()))
	d := mustDecide(t, svc, "tenant-a", "user-1", at())
	if d.Action != contract.DecisionHold || len(d.Budgets) != 2 {
		t.Fatalf("decision %+v", d)
	}
}

func TestUnknownHarnessRejected(t *testing.T) {
	svc, _ := newSvc(t)
	ev := usage("bad", "tenant-a", 1, at())
	ev.HarnessID = "gemini-cli"
	_, err := svc.Ingest(context.Background(), ev)
	if err == nil {
		t.Fatal("expected harness error")
	}
}

func TestEmitterFailureRollsBack(t *testing.T) {
	rec := &recorder{failOn: spend.ActionBudgetWarning}
	svc, err := spend.New(testTable(t), rec)
	if err != nil {
		t.Fatal(err)
	}
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	_, err = svc.Ingest(context.Background(), usage("boom", "tenant-a", 8000, at()))
	if err == nil {
		t.Fatal("expected sink error")
	}
	d := mustDecide(t, svc, "tenant-a", "user-1", at())
	if d.Budgets[0].SpendUSD != "0.000000" || d.Action != contract.DecisionAllow {
		t.Fatalf("rolled back state %+v", d)
	}
	if rec.count(spend.ActionUsageRecorded) != 0 || rec.count(spend.ActionBudgetWarning) != 0 {
		t.Fatalf("partial audit retained: %+v", rec.snapshot())
	}
}

func TestRollupGroups(t *testing.T) {
	svc, _ := newSvc(t)
	ev := usage("r1", "tenant-a", 100, at())
	ev.EndpointID = "ep-9"
	ev.HarnessID = "opencode"
	mustIngest(t, svc, ev)
	ev2 := usage("r2", "tenant-a", 40, at())
	ev2.UserID = "user-2"
	ev2.OutputTokens = 5
	mustIngest(t, svc, ev2)
	from := time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 1)
	for _, tc := range []struct {
		group string
		keys  int
	}{
		{spend.GroupUser, 2},
		{spend.GroupEndpoint, 2},
		{spend.GroupHarness, 2},
		{spend.GroupModel, 1},
		{spend.GroupRepo, 1},
		{spend.GroupSession, 1},
		{spend.GroupTeam, 1},
	} {
		rows, err := svc.Rollup(context.Background(), spend.RollupQuery{
			TenantID: "tenant-a", Group: tc.group, From: from, To: to,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != tc.keys {
			t.Fatalf("group %s rows %+v", tc.group, rows)
		}
	}
}

func fmtUSD(micros int64) string {
	return sprintfUSD(micros)
}

func sprintfUSD(micros int64) string {
	return fmt.Sprintf("%d.%06d", micros/1_000_000, micros%1_000_000)
}

func TestRecordAndStatusUseControlPlaneContract(t *testing.T) {
	svc, rec := newSvc(t)
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	now := time.Now().UTC()
	ev := contract.Event{
		TenantID:          "tenant-a",
		UserID:            "user-1",
		EndpointID:        "ep-1",
		HarnessInstanceID: "cursor",
		SessionID:         "sess-1",
		Model:             "example-fast",
		TokensIn:          8000,
		Metered:           true,
		AtUnixNano:        now.UnixNano(),
	}
	if err := svc.Record(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if err := svc.Record(context.Background(), ev); err != nil {
		t.Fatal(err)
	}
	if rec.count(spend.ActionUsageRecorded) != 1 || rec.count(spend.ActionBudgetWarning) != 1 {
		t.Fatalf("recorded=%d warn=%d", rec.count(spend.ActionUsageRecorded), rec.count(spend.ActionBudgetWarning))
	}
	st, err := svc.Status(context.Background(), "tenant-a", spend.ScopeUser, "user-1", spend.PeriodMonth)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != contract.StateWarn || st.WarnPct != 80 || st.SpentUSD != "0.008000" || !st.Metered {
		t.Fatalf("status %+v", st)
	}
	opaque := ev
	opaque.HarnessInstanceID = "inst-not-a-family"
	opaque.TokensIn = 1
	opaque.UserID = "user-2"
	if err := svc.Record(context.Background(), opaque); err != nil {
		t.Fatal(err)
	}
	unmetered := contract.Event{
		TenantID: "tenant-a", UserID: "user-9", Model: "seat", TokensIn: 50,
		Metered: false, AtUnixNano: now.UnixNano(),
	}
	if err := svc.Record(context.Background(), unmetered); err != nil {
		t.Fatal(err)
	}
	unmetered.AmountUSD = "1.00"
	if err := svc.Record(context.Background(), unmetered); err == nil {
		t.Fatal("expected unmetered amount to be rejected")
	}
	if _, err := svc.Status(context.Background(), "tenant-b", spend.ScopeUser, "user-1", spend.PeriodMonth); !errors.Is(err, spend.ErrNotFound) {
		t.Fatalf("missing status err %v", err)
	}
}

type captureWriter struct {
	calls []auditCall
	fail  int
}

type auditCall struct {
	tenant, actor, action, target string
	payload                       []byte
}

func (w *captureWriter) Append(_ context.Context, tenantID, actor, action, target string, payload []byte, _ time.Time) error {
	w.fail--
	if w.fail == 0 {
		return errors.New("audit append failed")
	}
	w.calls = append(w.calls, auditCall{tenantID, actor, action, target, append([]byte(nil), payload...)})
	return nil
}

func TestWriterEmitterUsesAuditWriter(t *testing.T) {
	w := &captureWriter{fail: -1}
	svc, err := spend.New(testTable(t), spend.WriterEmitter{Writer: w})
	if err != nil {
		t.Fatal(err)
	}
	mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.01"))
	mustIngest(t, svc, usage("e1", "tenant-a", 8000, at()))
	var sawUsage bool
	for _, call := range w.calls {
		if call.action == spend.ActionUsageRecorded {
			sawUsage = true
			if call.tenant != "tenant-a" || call.actor != "spend-tracker" || !jsonObject(call.payload) {
				t.Fatalf("call %+v", call)
			}
		}
	}
	if !sawUsage {
		t.Fatalf("calls %+v", w.calls)
	}
	w.fail = 1
	before := len(w.calls)
	_, err = svc.Ingest(context.Background(), usage("e2", "tenant-a", 5000, at()))
	if err == nil {
		t.Fatal("expected audit failure")
	}
	if len(w.calls) != before {
		t.Fatalf("failed batch retained a call: %d -> %d", before, len(w.calls))
	}
	d := mustDecide(t, svc, "tenant-a", "user-1", at())
	if d.Budgets[0].SpendUSD != "0.008000" {
		t.Fatalf("ledger kept a rolled-back ingest: %+v", d)
	}
}

func jsonObject(b []byte) bool {
	return len(b) > 0 && b[0] == '{'
}

func TestUpdateBudgetChangesTheCap(t *testing.T) {
	svc, rec := newSvc(t)
	created := mustBudget(t, svc, budgetUser("tenant-a", "user-1", "0.010000"))
	mustIngest(t, svc, usage("e1", "tenant-a", 10000, at()))
	held := mustDecide(t, svc, "tenant-a", "user-1", at())
	if held.Action != contract.DecisionHold {
		t.Fatalf("before edit %+v", held)
	}
	updated, err := svc.UpdateBudget(context.Background(), created.ID, spend.BudgetPatch{
		TenantID: "tenant-a", CapUSD: "1.000000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.CapUSD != "1.000000" || updated.Scope != spend.ScopeUser || updated.ScopeID != "user-1" || updated.WarnPercent != "80" {
		t.Fatalf("updated %+v", updated)
	}
	lifted := mustDecide(t, svc, "tenant-a", "user-1", at())
	if lifted.Action != contract.DecisionAllow || lifted.Budgets[0].CapUSD != "1.000000" {
		t.Fatalf("after edit %+v", lifted)
	}
	if rec.count(spend.ActionBudgetUpdated) != 1 {
		t.Fatal("budget update was not audited")
	}
	if _, err := svc.UpdateBudget(context.Background(), created.ID, spend.BudgetPatch{
		TenantID: "tenant-b", CapUSD: "2.00",
	}); !errors.Is(err, spend.ErrNotFound) {
		t.Fatalf("other tenant err %v", err)
	}
}

func TestUpdateBudgetRejectsANonPositiveCap(t *testing.T) {
	svc, _ := newSvc(t)
	created := mustBudget(t, svc, budgetUser("tenant-a", "user-1", "1.00"))
	_, err := svc.UpdateBudget(context.Background(), created.ID, spend.BudgetPatch{
		TenantID: "tenant-a", CapUSD: "0",
	})
	if err == nil {
		t.Fatal("zero cap was accepted")
	}
}
