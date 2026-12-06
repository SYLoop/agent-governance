package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yansigit/agent-governance/contracts/harness"
	"github.com/yansigit/agent-governance/contracts/rbac"
	"github.com/yansigit/agent-governance/contracts/registry"
)

// CreateTenant inserts a tenant and the first audit record.
// retentionDays 0 becomes 30. plan "" becomes "oss".
func (db *DB) CreateTenant(ctx context.Context, actor, name, plan string, retentionDays int, at time.Time) (registry.Tenant, error) {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > 200 {
		return registry.Tenant{}, fmt.Errorf("%w: name", ErrInvalid)
	}
	var err error
	plan, err = normalizePlan(plan)
	if err != nil {
		return registry.Tenant{}, err
	}
	if retentionDays == 0 {
		retentionDays = 30
	}
	if retentionDays < 1 || retentionDays > 3650 {
		return registry.Tenant{}, fmt.Errorf("%w: retention_days", ErrInvalid)
	}
	actor, err = cleanActor(actor)
	if err != nil {
		return registry.Tenant{}, err
	}
	id := newUUID()
	at = at.UTC()
	tenant := registry.Tenant{ID: id, Name: name, Plan: plan, RetentionDays: retentionDays, CreatedAt: at}
	err = db.withTenant(ctx, id, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO tenants (id, tenant_id, name, plan, retention_days, created_at)
			VALUES ($1, $1, $2, $3, $4, $5)`, id, name, plan, retentionDays, at)
		if err != nil {
			return mapErr(err)
		}
		return appendAudit(ctx, tx, id, actor, "tenant.create", id, map[string]any{
			"name": name, "plan": plan, "retention_days": retentionDays,
		}, at)
	})
	if err != nil {
		return registry.Tenant{}, err
	}
	return tenant, nil
}

// GetTenant returns the tenant whose id is the row-level security scope.
func (db *DB) GetTenant(ctx context.Context, tenantID string) (registry.Tenant, error) {
	var t registry.Tenant
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `
			SELECT id::text, name, plan, retention_days, created_at
			FROM tenants WHERE id = $1`, tenantID).Scan(&t.ID, &t.Name, &t.Plan, &t.RetentionDays, &t.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	return t, err
}

// CreateUser adds a person. role must be a contracts/rbac name.
func (db *DB) CreateUser(ctx context.Context, tenantID, actor, email, role, idpSubject string, at time.Time) (registry.User, error) {
	email = strings.TrimSpace(email)
	if email == "" || len(email) > 320 || !strings.Contains(email, "@") {
		return registry.User{}, fmt.Errorf("%w: email", ErrInvalid)
	}
	parsed, ok := rbac.Parse(role)
	if !ok {
		return registry.User{}, fmt.Errorf("%w: role", ErrInvalid)
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return registry.User{}, err
	}
	id := newUUID()
	at = at.UTC()
	user := registry.User{
		ID: id, TenantID: tenantID, Email: email, Role: string(parsed),
		IDPSubject: strings.TrimSpace(idpSubject), CreatedAt: at,
	}
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO users (id, tenant_id, email, role, idp_subject, created_at)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			id, tenantID, user.Email, user.Role, user.IDPSubject, at)
		if err != nil {
			return mapErr(err)
		}
		return appendAudit(ctx, tx, tenantID, actor, "user.create", id, map[string]any{
			"email": user.Email, "role": user.Role,
		}, at)
	})
	if err != nil {
		return registry.User{}, err
	}
	return user, nil
}

// ListUsers returns the tenant's users ordered by email.
func (db *DB) ListUsers(ctx context.Context, tenantID string) ([]registry.User, error) {
	var out []registry.User
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text, tenant_id::text, email, role, idp_subject, created_at
			FROM users ORDER BY email, id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u registry.User
			if err := rows.Scan(&u.ID, &u.TenantID, &u.Email, &u.Role, &u.IDPSubject, &u.CreatedAt); err != nil {
				return err
			}
			out = append(out, u)
		}
		return rows.Err()
	})
	if out == nil {
		out = []registry.User{}
	}
	return out, err
}

// EnrollEndpoint registers a machine. user_id, when set, must belong to the tenant.
func (db *DB) EnrollEndpoint(ctx context.Context, tenantID, actor string, in registry.NewEndpoint, at time.Time) (registry.Endpoint, error) {
	in.Hostname = strings.TrimSpace(in.Hostname)
	in.OS = strings.TrimSpace(in.OS)
	in.EndpointVersion = strings.TrimSpace(in.EndpointVersion)
	in.TeamID = strings.TrimSpace(in.TeamID)
	in.UserID = strings.TrimSpace(in.UserID)
	if in.Hostname == "" || len(in.Hostname) > 253 || in.OS == "" || in.EndpointVersion == "" {
		return registry.Endpoint{}, fmt.Errorf("%w: endpoint", ErrInvalid)
	}
	if in.UserID != "" {
		if err := checkUUID(in.UserID); err != nil {
			return registry.Endpoint{}, err
		}
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return registry.Endpoint{}, err
	}
	id := newUUID()
	at = at.UTC()
	ep := registry.Endpoint{
		ID: id, TenantID: tenantID, UserID: in.UserID, TeamID: in.TeamID,
		Hostname: in.Hostname, OS: in.OS, EndpointVersion: in.EndpointVersion,
		EnrolledAt: at, LastSeenAt: at,
	}
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		if in.UserID != "" {
			var one int
			err := tx.QueryRow(ctx, `SELECT 1 FROM users WHERE id = $1`, in.UserID).Scan(&one)
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("%w: user", ErrInvalid)
			}
			if err != nil {
				return err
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
			return mapErr(err)
		}
		return appendAudit(ctx, tx, tenantID, actor, "endpoint.enroll", id, map[string]any{
			"hostname": in.Hostname, "os": in.OS, "user_id": in.UserID, "team_id": in.TeamID,
		}, at)
	})
	if err != nil {
		return registry.Endpoint{}, err
	}
	return ep, nil
}

// GetEndpoint returns one machine in the tenant. Another tenant's id is not found.
func (db *DB) GetEndpoint(ctx context.Context, tenantID, endpointID string) (registry.Endpoint, error) {
	if err := checkUUID(endpointID); err != nil {
		return registry.Endpoint{}, err
	}
	var ep registry.Endpoint
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		return scanEndpoint(ctx, tx, endpointID, &ep)
	})
	return ep, err
}

// ListEndpoints returns the tenant's machines ordered by hostname.
func (db *DB) ListEndpoints(ctx context.Context, tenantID string) ([]registry.Endpoint, error) {
	var out []registry.Endpoint
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text, tenant_id::text, user_id::text, team_id, hostname, os,
			       endpoint_version, enrolled_at, last_seen_at
			FROM endpoints ORDER BY hostname, id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			ep, err := scanEndpointRow(rows)
			if err != nil {
				return err
			}
			out = append(out, ep)
		}
		return rows.Err()
	})
	if out == nil {
		out = []registry.Endpoint{}
	}
	return out, err
}

// TouchEndpoint updates last_seen_at.
func (db *DB) TouchEndpoint(ctx context.Context, tenantID, endpointID string, at time.Time) error {
	if err := checkUUID(endpointID); err != nil {
		return err
	}
	at = at.UTC()
	return db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE endpoints SET last_seen_at = $2 WHERE id = $1`, endpointID, at)
		if err != nil {
			return mapErr(err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return appendAudit(ctx, tx, tenantID, "system", "endpoint.touch", endpointID, map[string]any{
			"last_seen_at": at.UnixNano(),
		}, at)
	})
}

// ReportHarnesses upserts harness installs for one endpoint.
// Family aliases are stored as the canonical harness id.
func (db *DB) ReportHarnesses(ctx context.Context, tenantID, actor, endpointID string, found []registry.HarnessInput, at time.Time) ([]registry.HarnessInstance, error) {
	if err := checkUUID(endpointID); err != nil {
		return nil, err
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return nil, err
	}
	at = at.UTC()
	out := make([]registry.HarnessInstance, 0, len(found))
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var one int
		err := tx.QueryRow(ctx, `SELECT 1 FROM endpoints WHERE id = $1`, endpointID).Scan(&one)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		for _, item := range found {
			family, ok := harness.Lookup(strings.TrimSpace(item.Family))
			if !ok {
				return fmt.Errorf("%w: harness %q", ErrInvalid, item.Family)
			}
			version := strings.TrimSpace(item.Version)
			hash := strings.TrimSpace(item.ConfigHash)
			if version == "" || hash == "" || len(hash) > 256 {
				return fmt.Errorf("%w: harness version", ErrInvalid)
			}
			id := newUUID()
			var inst registry.HarnessInstance
			err := tx.QueryRow(ctx, `
				INSERT INTO harness_instances (
					id, tenant_id, endpoint_id, family, version, config_hash, discovered_at
				) VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (tenant_id, endpoint_id, family) DO UPDATE
				SET version = EXCLUDED.version,
				    config_hash = EXCLUDED.config_hash,
				    discovered_at = EXCLUDED.discovered_at
				RETURNING id::text, tenant_id::text, endpoint_id::text, family, version, config_hash, discovered_at`,
				id, tenantID, endpointID, family.ID, version, hash, at).Scan(
				&inst.ID, &inst.TenantID, &inst.EndpointID, &inst.Family, &inst.Version, &inst.ConfigHash, &inst.DiscoveredAt)
			if err != nil {
				return mapErr(err)
			}
			out = append(out, inst)
		}
		return appendAudit(ctx, tx, tenantID, actor, "harness.report", endpointID, map[string]any{
			"count": len(out),
		}, at)
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ListHarnesses returns installs on one endpoint.
func (db *DB) ListHarnesses(ctx context.Context, tenantID, endpointID string) ([]registry.HarnessInstance, error) {
	if err := checkUUID(endpointID); err != nil {
		return nil, err
	}
	var out []registry.HarnessInstance
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text, tenant_id::text, endpoint_id::text, family, version, config_hash, discovered_at
			FROM harness_instances WHERE endpoint_id = $1 ORDER BY family`, endpointID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var inst registry.HarnessInstance
			if err := rows.Scan(&inst.ID, &inst.TenantID, &inst.EndpointID, &inst.Family, &inst.Version, &inst.ConfigHash, &inst.DiscoveredAt); err != nil {
				return err
			}
			out = append(out, inst)
		}
		return rows.Err()
	})
	if out == nil {
		out = []registry.HarnessInstance{}
	}
	return out, err
}

func scanEndpoint(ctx context.Context, tx pgx.Tx, id string, ep *registry.Endpoint) error {
	var userID *string
	err := tx.QueryRow(ctx, `
		SELECT id::text, tenant_id::text, user_id::text, team_id, hostname, os,
		       endpoint_version, enrolled_at, last_seen_at
		FROM endpoints WHERE id = $1`, id).Scan(
		&ep.ID, &ep.TenantID, &userID, &ep.TeamID, &ep.Hostname, &ep.OS,
		&ep.EndpointVersion, &ep.EnrolledAt, &ep.LastSeenAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if userID != nil {
		ep.UserID = *userID
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanEndpointRow(row rowScanner) (registry.Endpoint, error) {
	var ep registry.Endpoint
	var userID *string
	err := row.Scan(&ep.ID, &ep.TenantID, &userID, &ep.TeamID, &ep.Hostname, &ep.OS,
		&ep.EndpointVersion, &ep.EnrolledAt, &ep.LastSeenAt)
	if userID != nil {
		ep.UserID = *userID
	}
	return ep, err
}

func normalizePlan(plan string) (string, error) {
	plan = strings.TrimSpace(plan)
	if plan == "" {
		return "oss", nil
	}
	switch plan {
	case "oss", "team", "enterprise":
		return plan, nil
	default:
		return "", fmt.Errorf("%w: plan", ErrInvalid)
	}
}
