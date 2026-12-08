package datastore

import (
	"context"
	_ "embed"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

//go:embed sql/001_v1.sql
var schemaV1 string

var dbNameRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)

// SpendIndex is the secondary index the tuning experiment adds.
const SpendIndex = "spend_events_tenant_model_time"

// SpendIndexDDL builds the index without blocking writers.
const SpendIndexDDL = `CREATE INDEX CONCURRENTLY ` + SpendIndex +
	` ON spend_events (tenant_id, model, occurred_at)`

const SpendPartIndexDDL = `CREATE INDEX spend_events_part_tenant_model_time` +
	` ON spend_events_part (tenant_id, model, occurred_at)`

const AuditIndexDDL = `CREATE INDEX audit_ingest_tenant_ts` +
	` ON audit_ingest (tenant_id, ts)`

// SchemaV1 is the pre-expand ingestion schema.
func SchemaV1() string {
	return schemaV1
}

// ApplySchema creates the lab tables and one partition per month that the
// seed and the live inserts will touch.
func ApplySchema(ctx context.Context, conn *pgx.Conn, now time.Time) error {
	if err := execScript(ctx, conn, schemaV1); err != nil {
		return err
	}
	return execScript(ctx, conn, PartitionDDL(now))
}

// PartitionDDL covers every month from 40 days before now through the next
// month, so a 30-day seed on the first of a month still has a partition.
func PartitionDDL(now time.Time) string {
	now = now.UTC()
	earliest := now.AddDate(0, 0, -40)
	start := time.Date(earliest.Year(), earliest.Month(), 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
	var b strings.Builder
	for month := start; !month.After(end); month = month.AddDate(0, 1, 0) {
		writePartition(&b, "spend_events_part", month)
		writePartition(&b, "audit_ingest", month)
	}
	return b.String()
}

func writePartition(b *strings.Builder, parent string, month time.Time) {
	next := month.AddDate(0, 1, 0)
	fmt.Fprintf(b, "CREATE TABLE %s_%s PARTITION OF %s FOR VALUES FROM ('%s') TO ('%s');\n",
		parent, month.Format("2006_01"), parent,
		month.Format("2006-01-02"), next.Format("2006-01-02"))
}

func execScript(ctx context.Context, conn *pgx.Conn, script string) error {
	if _, err := conn.PgConn().Exec(ctx, script).ReadAll(); err != nil {
		return fmt.Errorf("schema: %w", err)
	}
	return nil
}

// RecreateDatabase drops and creates name, and returns a DSN that selects it.
// name must be a simple identifier. The admin DSN is not logged.
func RecreateDatabase(ctx context.Context, adminDSN, name string) (string, error) {
	if !dbNameRe.MatchString(name) {
		return "", fmt.Errorf("invalid database name %q", name)
	}
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return "", err
	}
	defer func() { _ = admin.Close(ctx) }()

	if _, err := admin.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()`, name); err != nil {
		return "", err
	}
	if _, err := admin.Exec(ctx, `DROP DATABASE IF EXISTS `+name); err != nil {
		return "", err
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		return "", err
	}
	return withDatabase(adminDSN, name)
}

// DropDatabase removes a lab database created by RecreateDatabase.
func DropDatabase(ctx context.Context, adminDSN, name string) error {
	if !dbNameRe.MatchString(name) {
		return fmt.Errorf("invalid database name %q", name)
	}
	admin, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return err
	}
	defer func() { _ = admin.Close(ctx) }()
	if _, err := admin.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = $1 AND pid <> pg_backend_pid()`, name); err != nil {
		return err
	}
	_, err = admin.Exec(ctx, `DROP DATABASE IF EXISTS `+name)
	return err
}

func withDatabase(dsn, name string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

// PostgresVersion returns the server's version string.
func PostgresVersion(ctx context.Context, conn *pgx.Conn) (string, error) {
	var v string
	if err := conn.QueryRow(ctx, `SELECT version()`).Scan(&v); err != nil {
		return "", err
	}
	return v, nil
}
