package accounts

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

//go:embed schema.sql
var schemaSQL string

var roleIdent = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)

// Postgres stores accounts in the control-plane database.
// The table has no row level security: login looks up a globally unique
// email before a tenant is known. Every other query is made by the console
// with the session tenant, and the table has no foreign key so control-plane
// truncation is unchanged.
type Postgres struct {
	pool *pgxpool.Pool
}

// Migrate creates console_accounts and grants the application role.
func Migrate(ctx context.Context, adminDSN, appRole string) error {
	if !roleIdent.MatchString(appRole) {
		return fmt.Errorf("%w: app role", ErrInvalid)
	}
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.PgConn().Exec(ctx, schemaSQL).ReadAll(); err != nil {
		return fmt.Errorf("console accounts migrate: %w", err)
	}
	grant := fmt.Sprintf("GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE console_accounts TO %s", appRole)
	if _, err := conn.Exec(ctx, grant); err != nil {
		return fmt.Errorf("grant console_accounts: %w", err)
	}
	return nil
}

// Open connects as the application role.
func Open(ctx context.Context, appDSN string) (*Postgres, error) {
	pool, err := pgxpool.New(ctx, appDSN)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return &Postgres{pool: pool}, nil
}

// Close releases the pool.
func (p *Postgres) Close() {
	p.pool.Close()
}

// Create inserts a local account.
func (p *Postgres) Create(ctx context.Context, tenantID, email, role, password, idpSubject string) (Account, error) {
	acc, hash, err := newAccount(tenantID, email, role, password, idpSubject)
	if err != nil {
		return Account{}, err
	}
	_, err = p.pool.Exec(ctx, `
		INSERT INTO console_accounts (id, tenant_id, email, role, password_hash, idp_subject, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		acc.ID, acc.TenantID, acc.Email, acc.Role, string(hash), acc.IDPSubject, time.Now().UTC())
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Account{}, ErrConflict
		}
		return Account{}, err
	}
	return acc, nil
}

// Authenticate checks email and password.
func (p *Postgres) Authenticate(ctx context.Context, email, password string) (Account, error) {
	email = normalizeEmail(email)
	var (
		acc  Account
		hash string
	)
	err := p.pool.QueryRow(ctx, `
		SELECT id::text, tenant_id::text, email, role, idp_subject, password_hash
		FROM console_accounts WHERE email = $1`, email).Scan(
		&acc.ID, &acc.TenantID, &acc.Email, &acc.Role, &acc.IDPSubject, &hash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			compareUnknown(password)
			return Account{}, ErrUnauthorized
		}
		return Account{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return Account{}, ErrUnauthorized
	}
	return acc, nil
}

// DeleteAll removes every account. Tests use it between cases.
func (p *Postgres) DeleteAll(ctx context.Context) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM console_accounts`)
	return err
}

func compareUnknown(password string) {
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
}
