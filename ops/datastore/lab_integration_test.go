//go:build integration

package datastore

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestMigrationAndExplainAgainstPostgres(t *testing.T) {
	admin := os.Getenv("GOVERNANCE_TEST_DATABASE_URL")
	if admin == "" {
		t.Fatal("GOVERNANCE_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	name := fmt.Sprintf("labit_%d", os.Getpid())
	dsn, err := RecreateDatabase(ctx, admin, name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := DropDatabase(context.Background(), admin, name); err != nil {
			t.Errorf("drop database: %v", err)
		}
	})
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	now := time.Now().UTC()
	if err := ApplySchema(ctx, conn, now); err != nil {
		t.Fatal(err)
	}
	plan, err := SeedSpend(ctx, conn, 20000, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := Analyze(ctx, conn, "spend_events"); err != nil {
		t.Fatal(err)
	}
	before, err := ExplainAnalyze(ctx, conn, SpendQuery, plan.Tenant, plan.Model, plan.From, plan.To)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := LastExecutionTimeMS(before); !ok {
		t.Fatalf("before plan has no execution time:\n%s", before)
	}
	if _, err := conn.Exec(ctx, SpendIndexDDL); err != nil {
		t.Fatal(err)
	}
	if err := Analyze(ctx, conn, "spend_events"); err != nil {
		t.Fatal(err)
	}
	after, err := ExplainAnalyze(ctx, conn, SpendQuery, plan.Tenant, plan.Model, plan.From, plan.To)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := LastExecutionTimeMS(after); !ok {
		t.Fatalf("after plan has no execution time:\n%s", after)
	}
	_ = conn.Close(ctx)

	result, err := RunMigration(ctx, dsn, MigrateConfig{Concurrency: 4, Hold: 250 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if result.Errors != 0 {
		t.Fatalf("migration errors = %d retries = %d sample = %s", result.Errors, result.Retries, result.SampleError)
	}
	if result.Requests == 0 {
		t.Fatal("migration served no requests")
	}
	for _, phase := range result.Phases {
		if phase.Requests == 0 {
			t.Fatalf("phase %s served no requests", phase.Name)
		}
		if phase.Errors != 0 {
			t.Fatalf("phase %s errors = %d", phase.Name, phase.Errors)
		}
	}
}
