package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yansigit/agent-governance/contracts/registry"
)

// IssuedCert is the serial and validity the gateway records after it signs
// a client certificate. The private key never enters the database.
type IssuedCert struct {
	Serial    string
	NotBefore time.Time
	NotAfter  time.Time
}

var (
	tokenPlain = regexp.MustCompile(`^agtok_[A-Za-z0-9_-]{43}$`)
	serialHex  = regexp.MustCompile(`^[0-9a-f]{8,128}$`)
)

// TokenHash is the SHA-256 of the enrolment token string, including the agtok_ prefix.
func TokenHash(plaintext string) []byte {
	sum := sha256.Sum256([]byte(plaintext))
	return sum[:]
}

// CreateEnrolmentToken stores a one-time token for the tenant and returns the
// plaintext once. expires at or before now is rejected by the caller that
// mints tokens; this method stores the expiry it is given so tests can
// insert an already-expired token.
func (db *DB) CreateEnrolmentToken(ctx context.Context, tenantID, actor string, expires, now time.Time) (string, error) {
	if err := checkUUID(tenantID); err != nil {
		return "", err
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return "", err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	plain := "agtok_" + base64.RawURLEncoding.EncodeToString(raw)
	id := newUUID()
	now = now.UTC()
	expires = expires.UTC()
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO enrolment_tokens (id, tenant_id, token_hash, expires_at, created_at)
			VALUES ($1, $2, $3, $4, $5)`,
			id, tenantID, TokenHash(plain), expires, now)
		if err != nil {
			return mapErr(err)
		}
		return appendAudit(ctx, tx, tenantID, actor, "enrolment_token.create", id, map[string]any{
			"expires_at": expires,
		}, now)
	})
	if err != nil {
		return "", err
	}
	return plain, nil
}

// EnrolWithToken consumes a one-time token, inserts the endpoint, and records
// the client certificate serial. issue runs inside the transaction after the
// endpoint id exists and before commit. A failure rolls the token back to unused.
func (db *DB) EnrolWithToken(ctx context.Context, token string, in registry.NewEndpoint, now time.Time, issue func(tenantID, endpointID string) (IssuedCert, error)) (registry.Endpoint, IssuedCert, error) {
	in, err := normalizeEndpoint(in)
	if err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	hash, err := plaintextHash(token)
	if err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	now = now.UTC()
	endpointID := newUUID()
	var (
		ep     registry.Endpoint
		issued IssuedCert
	)
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var status string
	var tokenID, tenantID *string
	if err := tx.QueryRow(ctx, `
		SELECT out_status, out_token_id::text, out_tenant_id::text
		FROM governance_consume_enrolment_token($1, $2)`, hash, now).Scan(&status, &tokenID, &tenantID); err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	if status != "ok" {
		return registry.Endpoint{}, IssuedCert{}, tokenStatus(status)
	}
	if tenantID == nil || *tenantID == "" {
		return registry.Endpoint{}, IssuedCert{}, ErrTokenInvalid
	}
	if _, err := tx.Exec(ctx, `SELECT set_config('app.tenant_id', $1, true)`, *tenantID); err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	issued, err = issue(*tenantID, endpointID)
	if err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	if err := validateIssued(issued, now); err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	ep, err = insertEndpoint(ctx, tx, endpointID, *tenantID, "endpoint", in, now)
	if err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO endpoint_certs (serial, tenant_id, endpoint_id, not_before, not_after, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		issued.Serial, *tenantID, endpointID, issued.NotBefore.UTC(), issued.NotAfter.UTC(), now); err != nil {
		return registry.Endpoint{}, IssuedCert{}, mapErr(err)
	}
	if err := appendAudit(ctx, tx, *tenantID, "endpoint", "endpoint_cert.issue", endpointID, map[string]any{
		"serial": issued.Serial,
	}, now); err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return registry.Endpoint{}, IssuedCert{}, err
	}
	return ep, issued, nil
}

// ActiveCert returns the endpoint id for a serial that is currently valid
// for that endpoint. A revoked or expired serial is not active.
func (db *DB) ActiveCert(ctx context.Context, tenantID, endpointID, serial string, now time.Time) (string, error) {
	if err := checkUUID(tenantID); err != nil {
		return "", err
	}
	if err := checkUUID(endpointID); err != nil {
		return "", err
	}
	if !serialHex.MatchString(serial) {
		return "", ErrNotFound
	}
	now = now.UTC()
	var got string
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var notBefore, notAfter time.Time
		var revoked *time.Time
		err := tx.QueryRow(ctx, `
			SELECT endpoint_id::text, not_before, not_after, revoked_at
			FROM endpoint_certs
			WHERE serial = $1 AND endpoint_id = $2`, serial, endpointID).Scan(&got, &notBefore, &notAfter, &revoked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if revoked != nil {
			return ErrCertRevoked
		}
		if now.Before(notBefore) || !now.Before(notAfter) {
			return ErrCertExpired
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return got, nil
}

// RevokeCert marks a client certificate serial revoked. Repeating the call
// for an already-revoked serial succeeds.
func (db *DB) RevokeCert(ctx context.Context, tenantID, actor, serial string, now time.Time) error {
	if err := checkUUID(tenantID); err != nil {
		return err
	}
	if !serialHex.MatchString(serial) {
		return ErrNotFound
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return err
	}
	now = now.UTC()
	return db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var endpointID string
		var revoked *time.Time
		err := tx.QueryRow(ctx, `
			SELECT endpoint_id::text, revoked_at FROM endpoint_certs WHERE serial = $1`, serial).Scan(&endpointID, &revoked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if revoked != nil {
			return nil
		}
		if _, err := tx.Exec(ctx, `UPDATE endpoint_certs SET revoked_at = $2 WHERE serial = $1 AND revoked_at IS NULL`, serial, now); err != nil {
			return err
		}
		return appendAudit(ctx, tx, tenantID, actor, "endpoint_cert.revoke", endpointID, map[string]any{
			"serial": serial,
		}, now)
	})
}

// RotateCert revokes the presented serial and records the replacement.
// issue runs inside the transaction. The presented serial must still be active.
func (db *DB) RotateCert(ctx context.Context, tenantID, actor, endpointID, oldSerial string, now time.Time, issue func() (IssuedCert, error)) (IssuedCert, error) {
	if err := checkUUID(tenantID); err != nil {
		return IssuedCert{}, err
	}
	if err := checkUUID(endpointID); err != nil {
		return IssuedCert{}, err
	}
	if !serialHex.MatchString(oldSerial) {
		return IssuedCert{}, ErrNotFound
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return IssuedCert{}, err
	}
	now = now.UTC()
	var issued IssuedCert
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var notBefore, notAfter time.Time
		var revoked *time.Time
		err := tx.QueryRow(ctx, `
			SELECT not_before, not_after, revoked_at
			FROM endpoint_certs
			WHERE serial = $1 AND endpoint_id = $2
			FOR UPDATE`, oldSerial, endpointID).Scan(&notBefore, &notAfter, &revoked)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if revoked != nil {
			return ErrCertRevoked
		}
		if now.Before(notBefore) || !now.Before(notAfter) {
			return ErrCertExpired
		}
		issued, err = issue()
		if err != nil {
			return err
		}
		if err := validateIssued(issued, now); err != nil {
			return err
		}
		if issued.Serial == oldSerial {
			return fmt.Errorf("%w: serial", ErrInvalid)
		}
		tag, err := tx.Exec(ctx, `
			UPDATE endpoint_certs SET revoked_at = $2
			WHERE serial = $1 AND revoked_at IS NULL`, oldSerial, now)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrCertRevoked
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO endpoint_certs (serial, tenant_id, endpoint_id, not_before, not_after, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			issued.Serial, tenantID, endpointID, issued.NotBefore.UTC(), issued.NotAfter.UTC(), now); err != nil {
			return mapErr(err)
		}
		return appendAudit(ctx, tx, tenantID, actor, "endpoint_cert.rotate", endpointID, map[string]any{
			"old_serial": oldSerial, "serial": issued.Serial,
		}, now)
	})
	if err != nil {
		return IssuedCert{}, err
	}
	return issued, nil
}

func plaintextHash(token string) ([]byte, error) {
	if !tokenPlain.MatchString(token) {
		return nil, ErrTokenInvalid
	}
	return TokenHash(token), nil
}

func tokenStatus(status string) error {
	switch status {
	case "used":
		return ErrTokenUsed
	case "expired":
		return ErrTokenExpired
	default:
		return ErrTokenInvalid
	}
}

func validateIssued(issued IssuedCert, now time.Time) error {
	if !serialHex.MatchString(issued.Serial) {
		return fmt.Errorf("%w: serial", ErrInvalid)
	}
	if !issued.NotAfter.After(now) || !issued.NotAfter.After(issued.NotBefore) {
		return fmt.Errorf("%w: cert validity", ErrInvalid)
	}
	return nil
}

func normalizeEndpoint(in registry.NewEndpoint) (registry.NewEndpoint, error) {
	in.Hostname = strings.TrimSpace(in.Hostname)
	in.OS = strings.TrimSpace(in.OS)
	in.EndpointVersion = strings.TrimSpace(in.EndpointVersion)
	in.TeamID = strings.TrimSpace(in.TeamID)
	in.UserID = strings.TrimSpace(in.UserID)
	if in.Hostname == "" || len(in.Hostname) > 253 || in.OS == "" || in.EndpointVersion == "" {
		return registry.NewEndpoint{}, fmt.Errorf("%w: endpoint", ErrInvalid)
	}
	if in.UserID != "" {
		if err := checkUUID(in.UserID); err != nil {
			return registry.NewEndpoint{}, err
		}
	}
	return in, nil
}

func insertEndpoint(ctx context.Context, tx pgx.Tx, id, tenantID, actor string, in registry.NewEndpoint, at time.Time) (registry.Endpoint, error) {
	if in.UserID != "" {
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM users WHERE id = $1`, in.UserID).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return registry.Endpoint{}, fmt.Errorf("%w: user", ErrInvalid)
		}
		if err != nil {
			return registry.Endpoint{}, err
		}
	}
	var user any
	if in.UserID != "" {
		user = in.UserID
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO endpoints (
			id, tenant_id, user_id, team_id, hostname, os, endpoint_version, enrolled_at, last_seen_at
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)`,
		id, tenantID, user, in.TeamID, in.Hostname, in.OS, in.EndpointVersion, at)
	if err != nil {
		return registry.Endpoint{}, mapErr(err)
	}
	if err := appendAudit(ctx, tx, tenantID, actor, "endpoint.enroll", id, map[string]any{
		"hostname": in.Hostname, "os": in.OS, "user_id": in.UserID, "team_id": in.TeamID,
	}, at); err != nil {
		return registry.Endpoint{}, err
	}
	return registry.Endpoint{
		ID: id, TenantID: tenantID, UserID: in.UserID, TeamID: in.TeamID,
		Hostname: in.Hostname, OS: in.OS, EndpointVersion: in.EndpointVersion,
		EnrolledAt: at, LastSeenAt: at,
	}, nil
}
