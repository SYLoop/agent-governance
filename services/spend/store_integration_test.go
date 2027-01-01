//go:build integration

package spend_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	contract "github.com/SYLoop/agent-governance/contracts/spend"
	"github.com/SYLoop/agent-governance/services/spend"
	"github.com/SYLoop/agent-governance/services/store"
)

func openStoreTestDB(t *testing.T) *store.DB {
	t.Helper()
	admin := os.Getenv("GOVERNANCE_TEST_DATABASE_URL")
	if admin == "" {
		t.Fatal("GOVERNANCE_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	appDSN, err := store.PrepareAppRole(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Truncate(ctx, admin); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, appDSN)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}

func persistentService(t *testing.T, db *store.DB) *spend.Service {
	t.Helper()
	svc, err := spend.NewWithStore(db, testTable(t), spend.NopEmitter{})
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestPersistentLedgerSurvivesRestart(t *testing.T) {
	db := openStoreTestDB(t)
	ctx := context.Background()
	at := time.Now().UTC() // Status reads the current month
	month := time.Date(at.Year(), at.Month(), 1, 0, 0, 0, 0, time.UTC)
	tenant, err := db.CreateTenant(ctx, "ada", "Alpha", "team", 30, at)
	if err != nil {
		t.Fatal(err)
	}

	svc1 := persistentService(t, db)
	budget, err := svc1.CreateBudget(ctx, spend.NewBudget{
		TenantID:    tenant.ID,
		Scope:       spend.ScopeUser,
		ScopeID:     "user-1",
		Period:      spend.PeriodMonth,
		CapUSD:      "0.01",
		WarnPercent: "80",
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := usage("warn", tenant.ID, 8000, at)
	if _, err := svc1.Ingest(ctx, ev); err != nil {
		t.Fatal(err)
	}

	// A new instance has no in-memory history; every field comes from Postgres.
	svc2 := persistentService(t, db)
	status, err := svc2.Status(ctx, tenant.ID, spend.ScopeUser, "user-1", spend.PeriodMonth)
	if err != nil {
		t.Fatal(err)
	}
	if status.State != contract.StateWarn || status.SpentUSD != "0.008000" || status.CapUSD != "0.010000" || !status.Metered {
		t.Fatalf("status after restart = %+v", status)
	}
	dec := mustDecide(t, svc2, tenant.ID, "user-1", at)
	if dec.Action != contract.DecisionWarn || dec.Budgets[0].SpendUSD != "0.008000" {
		t.Fatalf("decision after restart = %+v", dec)
	}
	// The warning mark survived, so the next decision does not emit a duplicate.
	decAgain := mustDecide(t, svc2, tenant.ID, "user-1", at)
	if decAgain.Action != contract.DecisionWarn {
		t.Fatalf("second decision = %+v", decAgain)
	}
	if _, err := svc2.Ingest(ctx, usage("hold", tenant.ID, 2000, at)); err != nil {
		t.Fatal(err)
	}

	svc3 := persistentService(t, db)
	held := mustDecide(t, svc3, tenant.ID, "user-1", at)
	if held.Action != contract.DecisionHold || held.Budgets[0].HoldID == "" || held.Budgets[0].SpendUSD != "0.010000" {
		t.Fatalf("held after restart = %+v", held)
	}
	dup, err := svc3.Ingest(ctx, ev)
	if err != nil {
		t.Fatal(err)
	}
	if !dup.Duplicate || dup.CostUSD != "0.008000" {
		t.Fatalf("duplicate after restart = %+v", dup)
	}
	rows, err := svc3.Rollup(ctx, spend.RollupQuery{
		TenantID: tenant.ID,
		Group:    spend.GroupUser,
		From:     month,
		To:       month.AddDate(0, 1, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Key != "user-1" || rows[0].InputTokens != 10000 || rows[0].CostUSD != "0.010000" || rows[0].APIKeyEvents != 2 {
		t.Fatalf("rollup after restart = %+v", rows)
	}

	ov, err := svc3.GrantOverride(ctx, spend.NewOverride{
		TenantID:  tenant.ID,
		BudgetID:  budget.ID,
		At:        at,
		GrantedBy: "admin-1",
		Note:      "restart test",
	})
	if err != nil {
		t.Fatal(err)
	}
	svc4 := persistentService(t, db)
	lifted := mustDecide(t, svc4, tenant.ID, "user-1", at)
	if lifted.Action != contract.DecisionAllow || lifted.Reason != contract.ReasonOverride || !lifted.Budgets[0].Overridden || lifted.Budgets[0].OverrideID != ov.ID {
		t.Fatalf("override after restart = %+v", lifted)
	}

	later := month.AddDate(0, 2, 0)
	laterDec := mustDecide(t, svc4, tenant.ID, "user-1", later)
	if laterDec.Action != contract.DecisionAllow || laterDec.Budgets[0].SpendUSD != "0.000000" {
		t.Fatalf("later month after restart = %+v", laterDec)
	}
	svc5 := persistentService(t, db)
	if d := mustDecide(t, svc5, tenant.ID, "user-1", later); d.Action != contract.DecisionAllow {
		t.Fatalf("later month on new instance = %+v", d)
	}
	listed, err := svc5.ListBudgets(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].ID != budget.ID || listed[0].CapUSD != "0.010000" {
		t.Fatalf("budgets after restart = %+v", listed)
	}

	if err := db.VerifyAudit(ctx, tenant.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		action string
		want   int
	}{
		{spend.ActionBudgetCreated, 1},
		{spend.ActionUsageRecorded, 2},
		{spend.ActionBudgetWarning, 1},
		{spend.ActionBudgetHold, 1},
		{spend.ActionOverrideGranted, 1},
		{spend.ActionPeriodReset, 1},
	} {
		entries, err := db.ListAudit(ctx, tenant.ID, store.AuditFilter{Action: tc.action, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != tc.want {
			t.Fatalf("audit %s = %d, want %d", tc.action, len(entries), tc.want)
		}
	}
}

func TestPersistentLedgerBudgetUpdateSurvivesRestart(t *testing.T) {
	db := openStoreTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	tenant, err := db.CreateTenant(ctx, "ada", "Alpha", "team", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	svc := persistentService(t, db)
	budget, err := svc.CreateBudget(ctx, spend.NewBudget{
		TenantID: tenant.ID, Scope: spend.ScopeTenant, Period: spend.PeriodMonth, CapUSD: "0.01",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Ingest(ctx, usage("u1", tenant.ID, 10000, at)); err != nil {
		t.Fatal(err)
	}
	updated, err := svc.UpdateBudget(ctx, budget.ID, spend.BudgetPatch{
		TenantID: tenant.ID, CapUSD: "1.00", WarnPercent: "70",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.CapUSD != "1.000000" || updated.WarnPercent != "70" {
		t.Fatalf("updated = %+v", updated)
	}

	restarted := persistentService(t, db)
	got, err := restarted.GetBudget(ctx, tenant.ID, budget.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.CapUSD != "1.000000" || got.WarnPercent != "70" || got.Scope != spend.ScopeTenant {
		t.Fatalf("budget after restart = %+v", got)
	}
	dec := mustDecide(t, restarted, tenant.ID, "user-1", at)
	if dec.Action != contract.DecisionAllow || dec.Budgets[0].CapUSD != "1.000000" {
		t.Fatalf("decision after cap update = %+v", dec)
	}
	if _, err := restarted.GetBudget(ctx, "11111111-1111-4111-8111-111111111111", budget.ID); !errors.Is(err, spend.ErrNotFound) {
		t.Fatalf("cross-tenant budget err = %v", err)
	}
}

func TestPersistentLedgerConcurrencyAcrossInstances(t *testing.T) {
	db := openStoreTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	tenant, err := db.CreateTenant(ctx, "ada", "Alpha", "team", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	svcA := persistentService(t, db)
	svcB := persistentService(t, db)
	if _, err := svcA.CreateBudget(ctx, spend.NewBudget{
		TenantID: tenant.ID, Scope: spend.ScopeUser, ScopeID: "user-1",
		Period: spend.PeriodMonth, CapUSD: "0.01", WarnPercent: "80",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svcA.Ingest(ctx, usage("base", tenant.ID, 7900, at)); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, 90)
	for i := 0; i < 30; i++ {
		svc := svcA
		if i%2 == 1 {
			svc = svcB
		}
		wg.Add(2)
		go func(i int, svc *spend.Service) {
			defer wg.Done()
			if _, err := svc.Ingest(ctx, usage(fmt.Sprintf("c-%d", i), tenant.ID, 10, at)); err != nil {
				errCh <- err
			}
		}(i, svc)
		go func(svc *spend.Service) {
			defer wg.Done()
			if _, err := svc.Ingest(ctx, usage("dup", tenant.ID, 10, at)); err != nil {
				errCh <- err
			}
		}(svc)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	dec := mustDecide(t, svcB, tenant.ID, "user-1", at)
	if dec.Action != contract.DecisionWarn || dec.Budgets[0].SpendUSD != "0.008210" {
		t.Fatalf("concurrent decision = %+v", dec)
	}
	// 1 base + 30 unique + 1 duplicate ingested once.
	entries, err := db.ListAudit(ctx, tenant.ID, store.AuditFilter{Action: spend.ActionUsageRecorded, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 32 {
		t.Fatalf("usage audit rows = %d", len(entries))
	}
	warnings, err := db.ListAudit(ctx, tenant.ID, store.AuditFilter{Action: spend.ActionBudgetWarning, Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 {
		t.Fatalf("warning rows = %d", len(warnings))
	}
	if err := db.VerifyAudit(ctx, tenant.ID); err != nil {
		t.Fatal(err)
	}
}
