//go:build integration

package spend_test

import (
	"context"
	"os"
	"testing"
	"time"

	contract "github.com/yansigit/agent-governance/contracts/spend"
	"github.com/yansigit/agent-governance/services/spend"
	"github.com/yansigit/agent-governance/services/store"
)

func TestRecordAppendsHashChainedAudit(t *testing.T) {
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

	at := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	tenant, err := db.CreateTenant(ctx, "ada", "Alpha", "team", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	other, err := db.CreateTenant(ctx, "bea", "Beta", "oss", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	user, err := db.CreateUser(ctx, tenant.ID, "ada", "ada@alpha.example", "admin", "ada-idp", at)
	if err != nil {
		t.Fatal(err)
	}

	svc, err := spend.New(testTable(t), spend.WriterEmitter{Writer: db})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateBudget(ctx, spend.NewBudget{
		TenantID:    tenant.ID,
		Scope:       spend.ScopeUser,
		ScopeID:     user.ID,
		Period:      spend.PeriodMonth,
		CapUSD:      "0.01",
		WarnPercent: "80",
	}); err != nil {
		t.Fatal(err)
	}
	ev := contract.Event{
		TenantID:          tenant.ID,
		UserID:            user.ID,
		HarnessInstanceID: "claude-code",
		SessionID:         "sess-1",
		Model:             "example-fast",
		TokensIn:          10000,
		Metered:           true,
		AtUnixNano:        at.UnixNano(),
	}
	if err := svc.Record(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if err := svc.Record(ctx, ev); err != nil {
		t.Fatal(err)
	}

	entries, err := db.ListAudit(ctx, tenant.ID, store.AuditFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, entry := range entries {
		if entry.TenantID != tenant.ID {
			t.Fatalf("tenant %s on %s chain", entry.TenantID, tenant.ID)
		}
		counts[entry.Action]++
	}
	if counts[spend.ActionBudgetCreated] != 1 || counts[spend.ActionUsageRecorded] != 1 || counts[spend.ActionBudgetWarning] != 1 || counts[spend.ActionBudgetHold] != 1 {
		t.Fatalf("audit actions %+v", counts)
	}
	if err := db.VerifyAudit(ctx, tenant.ID); err != nil {
		t.Fatal(err)
	}

	otherEntries, err := db.ListAudit(ctx, other.ID, store.AuditFilter{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range otherEntries {
		if entry.Action == spend.ActionUsageRecorded {
			t.Fatal("usage event leaked into the other tenant chain")
		}
	}
}
