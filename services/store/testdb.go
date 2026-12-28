//go:build integration

package store

import (
	"context"
	"net/url"

	"github.com/jackc/pgx/v5"
)

// AppRole is the non-superuser role integration tests connect as.
const AppRole = "governance_app"

// PrepareAppRole creates the application role if needed and migrates.
// The password is a throwaway for local and CI databases, not a production secret.
func PrepareAppRole(ctx context.Context, adminDSN string) (string, error) {
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close(ctx) }()
	_, err = conn.Exec(ctx, `
		DO $$
		BEGIN
			IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'governance_app') THEN
				CREATE ROLE governance_app LOGIN PASSWORD 'governance_app'
					NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
			END IF;
		END $$`)
	if err != nil {
		return "", err
	}
	if _, err := conn.Exec(ctx, `
		ALTER ROLE governance_app WITH NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE
			LOGIN PASSWORD 'governance_app'`); err != nil {
		return "", err
	}
	if err := Migrate(ctx, adminDSN, AppRole); err != nil {
		return "", err
	}
	u, err := url.Parse(adminDSN)
	if err != nil {
		return "", err
	}
	u.User = url.UserPassword(AppRole, AppRole)
	return u.String(), nil
}

// Truncate removes tenant data. It uses the admin DSN because the application
// role cannot truncate the append-only tables.
func Truncate(ctx context.Context, adminDSN string) error {
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	_, err = conn.Exec(ctx, `
		TRUNCATE spend_overrides, spend_holds, spend_high_water, spend_periods,
		         spend_ledger, spend_budgets, session_events, kill_deliveries,
		         kill_switches, harness_sessions, endpoint_certs, enrolment_tokens,
		         audit_log, policy_pushes, policy_assignments, policy_versions,
		         policies, harness_instances, endpoints, users, tenants`)
	return err
}
