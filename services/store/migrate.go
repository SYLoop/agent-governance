package store

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

//go:embed schema.sql
var schemaSQL string

//go:embed enrol_schema.sql
var enrolSQL string

var roleIdent = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Migrate creates the control-plane tables, forces row level security, and
// grants the application role. appRole must already exist and must be
// NOSUPERUSER NOBYPASSRLS. Superusers bypass row level security, so the
// application must not connect as one.
func Migrate(ctx context.Context, adminDSN, appRole string) error {
	if !roleIdent.MatchString(appRole) {
		return fmt.Errorf("%w: app role", ErrInvalid)
	}
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()

	var super, bypass bool
	err = conn.QueryRow(ctx, `SELECT rolsuper, rolbypassrls FROM pg_roles WHERE rolname = $1`, appRole).Scan(&super, &bypass)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: role %s does not exist", ErrInvalid, appRole)
	}
	if err != nil {
		return err
	}
	if super || bypass {
		return fmt.Errorf("%w: role %s must be NOSUPERUSER NOBYPASSRLS", ErrInvalid, appRole)
	}

	script := strings.ReplaceAll(schemaSQL+"\n"+enrolSQL, "__APP_ROLE__", appRole)
	// Simple protocol: the script is more than one statement.
	if _, err := conn.PgConn().Exec(ctx, script).ReadAll(); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	var dbname string
	if err := conn.QueryRow(ctx, `SELECT current_database()`).Scan(&dbname); err != nil {
		return err
	}
	grant := fmt.Sprintf("GRANT CONNECT ON DATABASE %s TO %s", quoteIdent(dbname), appRole)
	if _, err := conn.Exec(ctx, grant); err != nil {
		return fmt.Errorf("grant connect: %w", err)
	}
	return nil
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
