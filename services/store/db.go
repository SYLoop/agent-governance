package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var uuidRe = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// DB is the application connection. It is not a superuser.
type DB struct {
	pool *pgxpool.Pool
}

// Open connects as the application role. Call Migrate first.
func Open(ctx context.Context, appDSN string) (*DB, error) {
	pool, err := pgxpool.New(ctx, appDSN)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool}, nil
}

// Close releases the pool.
func (db *DB) Close() {
	db.pool.Close()
}

func (db *DB) withTenant(ctx context.Context, tenantID string, fn func(pgx.Tx) error) error {
	if err := checkUUID(tenantID); err != nil {
		return err
	}
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, tenantID); err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func checkUUID(id string) error {
	if !uuidRe.MatchString(id) {
		return fmt.Errorf("%w: id", ErrInvalid)
	}
	return nil
}

func newUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func lockKey(tenantID string) int64 {
	sum := sha256.Sum256([]byte("audit:" + tenantID))
	return int64(binary.BigEndian.Uint64(sum[:8]))
}

func cleanActor(actor string) (string, error) {
	actor = strings.TrimSpace(actor)
	if actor == "" {
		return "system", nil
	}
	if len(actor) > 200 || strings.ContainsAny(actor, "\r\n\x00") {
		return "", fmt.Errorf("%w: actor", ErrInvalid)
	}
	return actor, nil
}

func mapErr(err error) error {
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrConflict) || errors.Is(err, ErrInvalid) {
		return err
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return fmt.Errorf("%w", ErrConflict)
		case "23514", "23503", "23502", "22P02", "42501":
			return fmt.Errorf("%w: %s", ErrInvalid, pgErr.Message)
		}
		if strings.Contains(pgErr.Message, "append-only") {
			return fmt.Errorf("%w: append-only", ErrInvalid)
		}
	}
	return err
}

var visibleTables = map[string]struct{}{
	"tenants":            {},
	"users":              {},
	"endpoints":          {},
	"harness_instances":  {},
	"policies":           {},
	"policy_versions":    {},
	"policy_assignments": {},
	"policy_pushes":      {},
	"audit_log":          {},
	"harness_sessions":   {},
	"kill_switches":      {},
	"kill_deliveries":    {},
	"session_events":     {},
	"enrolment_tokens":   {},
	"endpoint_certs":     {},
	"spend_budgets":      {},
	"spend_ledger":       {},
	"spend_periods":      {},
	"spend_high_water":   {},
	"spend_holds":        {},
	"spend_overrides":    {},
}

// CountVisible runs SELECT count(*) with no tenant predicate.
// Row level security is what limits the count to the tenant argument.
func (db *DB) CountVisible(ctx context.Context, tenantID, table string) (int, error) {
	if _, ok := visibleTables[table]; !ok {
		return 0, fmt.Errorf("%w: table", ErrInvalid)
	}
	var n int
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n)
	})
	return n, err
}
