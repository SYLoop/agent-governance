// Command tamper rewrites one audit payload so a browser test can show a
// failed chain verification. It is not part of the console server.
package main

import (
	"context"
	"encoding/json"
	"log"
	"os"

	"github.com/jackc/pgx/v5"
)

type seedFile struct {
	AlphaTenant string `json:"alpha_tenant"`
}

func main() {
	admin := os.Getenv("GOVERNANCE_ADMIN_DATABASE_URL")
	if admin == "" {
		admin = os.Getenv("GOVERNANCE_TEST_DATABASE_URL")
	}
	if admin == "" {
		log.Fatal("GOVERNANCE_ADMIN_DATABASE_URL or GOVERNANCE_TEST_DATABASE_URL is required")
	}
	path := os.Getenv("CONSOLE_E2E_SEED_FILE")
	if path == "" {
		path = "e2e/seed.json"
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	var seed seedFile
	if err := json.Unmarshal(raw, &seed); err != nil {
		log.Fatal(err)
	}
	if seed.AlphaTenant == "" {
		log.Fatal("seed file has no alpha_tenant")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `ALTER TABLE audit_log DISABLE TRIGGER audit_log_append_only`); err != nil {
		log.Fatal(err)
	}
	defer func() {
		_, _ = conn.Exec(ctx, `ALTER TABLE audit_log ENABLE TRIGGER audit_log_append_only`)
	}()
	tag, err := conn.Exec(ctx, `
		UPDATE audit_log SET payload_canon = '{"tampered":true}'
		WHERE tenant_id = $1 AND chain_seq = 1`, seed.AlphaTenant)
	if err != nil {
		log.Fatal(err)
	}
	if tag.RowsAffected() != 1 {
		log.Fatalf("tamper rows = %d", tag.RowsAffected())
	}
}
