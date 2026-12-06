//go:build integration

package store_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yansigit/agent-governance/contracts/registry"
	"github.com/yansigit/agent-governance/services/audit"
	"github.com/yansigit/agent-governance/services/policy"
	"github.com/yansigit/agent-governance/services/store"
)

var (
	adminDSN string
	appDSN   string
	db       *store.DB
)

func TestMain(m *testing.M) {
	adminDSN = os.Getenv("GOVERNANCE_TEST_DATABASE_URL")
	if adminDSN == "" {
		panic("GOVERNANCE_TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	var err error
	appDSN, err = store.PrepareAppRole(ctx, adminDSN)
	if err != nil {
		panic(err)
	}
	db, err = store.Open(ctx, appDSN)
	if err != nil {
		panic(err)
	}
	code := m.Run()
	db.Close()
	os.Exit(code)
}

func reset(t *testing.T) {
	t.Helper()
	if err := store.Truncate(context.Background(), adminDSN); err != nil {
		t.Fatal(err)
	}
}

func TestMigrateRejectsSuperuserRole(t *testing.T) {
	err := store.Migrate(context.Background(), adminDSN, "governance")
	if !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("err = %v", err)
	}
}

func TestCrossTenantReadsDenied(t *testing.T) {
	reset(t)
	ctx := context.Background()
	at := time.Unix(1_700_000_000, 0).UTC()
	a, err := db.CreateTenant(ctx, "ada", "Alpha", "team", 90, at)
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.CreateTenant(ctx, "bea", "Beta", "oss", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	user, err := db.CreateUser(ctx, a.ID, "ada", "ada@alpha.example", "admin", "ada-idp", at)
	if err != nil {
		t.Fatal(err)
	}
	ep, err := db.EnrollEndpoint(ctx, a.ID, "ada", registry.NewEndpoint{
		UserID: user.ID, TeamID: "platform", Hostname: "ada-mbp", OS: "darwin", EndpointVersion: "0.1.0",
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetEndpoint(ctx, b.ID, ep.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("cross-tenant get = %v", err)
	}
	list, err := db.ListEndpoints(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("tenant B sees %d endpoints", len(list))
	}
	users, err := db.ListUsers(ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) != 0 {
		t.Fatalf("tenant B sees %d users", len(users))
	}
	visibleA, err := db.CountVisible(ctx, a.ID, "endpoints")
	if err != nil {
		t.Fatal(err)
	}
	visibleB, err := db.CountVisible(ctx, b.ID, "endpoints")
	if err != nil {
		t.Fatal(err)
	}
	if visibleA != 1 || visibleB != 0 {
		t.Fatalf("visible A=%d B=%d", visibleA, visibleB)
	}
	admin := adminConn(t)
	defer func() { _ = admin.Close(ctx) }()
	var total int
	if err := admin.QueryRow(ctx, `SELECT count(*) FROM endpoints`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 1 {
		t.Fatalf("admin count = %d", total)
	}
	var forced, enabled bool
	if err := admin.QueryRow(ctx, `
		SELECT c.relrowsecurity, c.relforcerowsecurity
		FROM pg_class c
		JOIN pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relname = 'endpoints'`).Scan(&enabled, &forced); err != nil {
		t.Fatal(err)
	}
	if !enabled || !forced {
		t.Fatalf("rls enabled=%v forced=%v", enabled, forced)
	}

	app := appConn(t)
	defer func() { _ = app.Close(ctx) }()
	tx, err := app.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, a.ID); err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO endpoints (
			id, tenant_id, team_id, hostname, os, endpoint_version, enrolled_at, last_seen_at
		) VALUES ($1, $2, '', 'smuggled', 'linux', '0', $3, $3)`,
		"33333333-3333-4333-8333-333333333333", b.ID, at)
	if err == nil {
		t.Fatal("cross-tenant insert was accepted")
	}
}

func TestHarnessAliasEvaluationAndEffectivePolicy(t *testing.T) {
	reset(t)
	ctx := context.Background()
	at := time.Unix(1_700_000_100, 0).UTC()
	tenant, err := db.CreateTenant(ctx, "ada", "Alpha", "", 0, at)
	if err != nil {
		t.Fatal(err)
	}
	if tenant.Plan != "oss" || tenant.RetentionDays != 30 {
		t.Fatalf("defaults = %+v", tenant)
	}
	if _, err := db.CreateUser(ctx, tenant.ID, "ada", "nope", "owner", "", at); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("bad role err = %v", err)
	}
	ep, err := db.EnrollEndpoint(ctx, tenant.ID, "ada", registry.NewEndpoint{
		Hostname: "box", OS: "linux", EndpointVersion: "0.1.0", TeamID: "core",
	}, at)
	if err != nil {
		t.Fatal(err)
	}
	got, err := db.ReportHarnesses(ctx, tenant.ID, "ada", ep.ID, []registry.HarnessInput{{
		Family: "cursor", Version: "1.2.3", ConfigHash: "abc",
	}}, at)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Family != "grok" {
		t.Fatalf("harness = %+v", got)
	}
	if _, err := db.ReportHarnesses(ctx, tenant.ID, "ada", ep.ID, []registry.HarnessInput{{
		Family: "gemini-cli", Version: "1", ConfigHash: "nope",
	}}, at); !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("unknown harness err = %v", err)
	}

	doc := policy.Document{
		Default: policy.EffectAllow,
		Rules: []policy.Rule{
			{Effect: policy.EffectDeny, CommandClass: "terraform-destroy"},
			{Effect: policy.EffectHold, CommandClass: "recursive-delete", PathGlob: "/workspace/**"},
		},
		BudgetRules: []byte(`{"cap_usd":"15","warn_pct":80}`),
	}
	rec, ver, err := db.CreatePolicy(ctx, tenant.ID, "ada", "default", doc, at)
	if err != nil {
		t.Fatal(err)
	}
	if ver.Version != 1 {
		t.Fatalf("version = %d", ver.Version)
	}
	loaded, err := db.GetPolicyVersion(ctx, tenant.ID, rec.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(loaded.Document.BudgetRules), "cap_usd") {
		t.Fatalf("budget rules were not stored: %s", loaded.Document.BudgetRules)
	}
	decision, err := db.Evaluate(ctx, tenant.ID, rec.ID, 1, policy.Action{
		CommandClass: "terraform-destroy", Tool: "shell", Path: "/repo",
	})
	if err != nil {
		t.Fatal(err)
	}
	if decision.Effect != policy.EffectDeny || decision.Version != 1 {
		t.Fatalf("decision = %+v", decision)
	}
	held, err := db.Evaluate(ctx, tenant.ID, rec.ID, 0, policy.Action{
		CommandClass: "recursive-delete", Path: "/workspace/src/main.go",
	})
	if err != nil {
		t.Fatal(err)
	}
	if held.Effect != policy.EffectHold {
		t.Fatalf("held = %+v", held)
	}
	next := policy.Document{Default: policy.EffectDeny, Rules: []policy.Rule{{Effect: policy.EffectAllow, Tool: "read"}}}
	ver2, err := db.AddPolicyVersion(ctx, tenant.ID, "ada", rec.ID, next, at.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if ver2.Version != 2 {
		t.Fatalf("version = %d", ver2.Version)
	}
	still, err := db.Evaluate(ctx, tenant.ID, rec.ID, 1, policy.Action{CommandClass: "terraform-destroy"})
	if err != nil {
		t.Fatal(err)
	}
	if still.Effect != policy.EffectDeny || still.Version != 1 {
		t.Fatalf("v1 changed: %+v", still)
	}

	tenantAsg, err := db.Assign(ctx, tenant.ID, "ada", rec.ID, 1, "tenant", tenant.ID, at)
	if err != nil {
		t.Fatal(err)
	}
	epAsg, err := db.Assign(ctx, tenant.ID, "ada", rec.ID, 2, "endpoint", ep.ID, at.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	effective, err := db.EffectiveAssignment(ctx, tenant.ID, ep.ID)
	if err != nil {
		t.Fatal(err)
	}
	if effective.ID != epAsg.ID || effective.Version != 2 {
		t.Fatalf("effective = %+v, tenant assignment %s", effective, tenantAsg.ID)
	}

	pushed, err := db.Push(ctx, tenant.ID, "ada", epAsg.ID, at.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(pushed.Receipts) != 1 || pushed.Pending != 1 {
		t.Fatalf("push = %+v", pushed)
	}
	ackAt := pushed.Receipts[0].PushedAt.Add(25 * time.Millisecond)
	ack, err := db.Ack(ctx, tenant.ID, "box", pushed.Receipts[0].ID, ackAt)
	if err != nil {
		t.Fatal(err)
	}
	if !ack.First || ack.EndpointID != ep.ID || ack.Seconds <= 0 {
		t.Fatalf("ack = %+v", ack)
	}
	again, err := db.Ack(ctx, tenant.ID, "box", pushed.Receipts[0].ID, ackAt.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if again.First || !again.AckedAt.Equal(ack.AckedAt) {
		t.Fatalf("repeat ack = %+v", again)
	}
	prop, err := db.Propagation(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if prop.Pushed != 1 || prop.Acked != 1 || prop.Pending != 0 {
		t.Fatalf("propagation = %+v", prop)
	}
	if _, err := db.GetEndpoint(ctx, tenant.ID, ep.ID); err != nil {
		t.Fatal(err)
	}
}

func TestTamperFailsVerificationAndExportStaysInsideTenant(t *testing.T) {
	reset(t)
	ctx := context.Background()
	at := time.Unix(1_700_000_200, 0).UTC()
	a, err := db.CreateTenant(ctx, "ada", "Alpha", "oss", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.CreateTenant(ctx, "bea", "Beta", "oss", 30, at)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.EnrollEndpoint(ctx, a.ID, "ada", registry.NewEndpoint{
		Hostname: "secret-host", OS: "linux", EndpointVersion: "0.1.0",
	}, at); err != nil {
		t.Fatal(err)
	}
	if _, _, err := db.CreatePolicy(ctx, a.ID, "ada", "guard", policy.Document{
		Default: policy.EffectDeny,
		Rules:   []policy.Rule{{Effect: policy.EffectAllow, Tool: "read"}},
	}, at); err != nil {
		t.Fatal(err)
	}
	if err := db.VerifyAudit(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	body, proof, err := db.ExportAudit(ctx, b.ID, "bea", "jsonl", at.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), "secret-host") || strings.Contains(string(body), a.ID) {
		t.Fatalf("tenant B export contains tenant A:\n%s", body)
	}
	if proof.TenantID != "" && proof.TenantID != b.ID {
		t.Fatalf("proof tenant = %s", proof.TenantID)
	}
	csvBody, _, err := db.ExportAudit(ctx, a.ID, "ada", "csv", at.Add(2*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(csvBody), "algorithm=sha256") || !strings.Contains(string(csvBody), "secret-host") {
		t.Fatalf("csv export missing proof or row:\n%s", csvBody)
	}
	if err := db.VerifyAudit(ctx, a.ID); err != nil {
		t.Fatalf("chain after export: %v", err)
	}

	admin := adminConn(t)
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, `UPDATE audit_log SET payload_canon = '{"tampered":true}' WHERE tenant_id = $1`, a.ID); err == nil {
		t.Fatal("append-only trigger allowed an update")
	}
	if _, err := admin.Exec(ctx, `DELETE FROM audit_log WHERE tenant_id = $1`, a.ID); err == nil {
		t.Fatal("append-only trigger allowed a delete")
	}
	if _, err := admin.Exec(ctx, `UPDATE policy_versions SET document = '{"rules":[],"default":"allow"}'`); err == nil {
		t.Fatal("policy version update was accepted")
	}
	if _, err := admin.Exec(ctx, `ALTER TABLE audit_log DISABLE TRIGGER audit_log_append_only`); err != nil {
		t.Fatal(err)
	}
	tag, err := admin.Exec(ctx, `
		UPDATE audit_log SET payload_canon = '{"tampered":true}'
		WHERE tenant_id = $1 AND chain_seq = 1`, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("tamper rows = %d", tag.RowsAffected())
	}
	if _, err := admin.Exec(ctx, `ALTER TABLE audit_log ENABLE TRIGGER audit_log_append_only`); err != nil {
		t.Fatal(err)
	}
	err = db.VerifyAudit(ctx, a.ID)
	if !errors.Is(err, audit.ErrTampered) {
		t.Fatalf("verify after tamper = %v, want tampered", err)
	}
	if err := db.VerifyAudit(ctx, b.ID); err != nil {
		t.Fatalf("tenant B chain should still verify: %v", err)
	}

	app := appConn(t)
	defer func() { _ = app.Close(ctx) }()
	tx, err := app.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `UPDATE audit_log SET actor = 'evil'`); err == nil {
		t.Fatal("application role updated the audit log")
	}
}

func adminConn(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), adminDSN)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func appConn(t *testing.T) *pgx.Conn {
	t.Helper()
	conn, err := pgx.Connect(context.Background(), appDSN)
	if err != nil {
		t.Fatal(err)
	}
	return conn
}
