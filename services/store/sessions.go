package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/contracts/harness"
)

// OpenSession records a running harness session unless a tenant or endpoint kill is active.
func (db *DB) OpenSession(ctx context.Context, tenantID, actor, endpointID, family string, at time.Time) (control.Session, error) {
	if err := checkUUID(endpointID); err != nil {
		return control.Session{}, err
	}
	fam, ok := harness.Lookup(strings.TrimSpace(family))
	if !ok {
		return control.Session{}, fmt.Errorf("%w: family", ErrInvalid)
	}
	if _, err := cleanActor(actor); err != nil {
		return control.Session{}, err
	}
	at = at.UTC()
	var sess control.Session
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		if err := endpointExists(ctx, tx, endpointID); err != nil {
			return err
		}
		var scope string
		err := tx.QueryRow(ctx, `
			SELECT scope FROM kill_switches
			WHERE released_at IS NULL AND (
				(scope = 'tenant' AND scope_id = $1) OR
				(scope = 'endpoint' AND scope_id = $2)
			)
			LIMIT 1`, tenantID, endpointID).Scan(&scope)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err == nil {
			return fmt.Errorf("%w: %s", ErrBlocked, scope)
		}
		id := newUUID()
		if _, err := tx.Exec(ctx, `
			INSERT INTO harness_sessions (
				id, tenant_id, endpoint_id, family, state, end_reason, started_at
			) VALUES ($1, $2, $3, $4, 'running', '', $5)`,
			id, tenantID, endpointID, fam.ID, at); err != nil {
			return mapErr(err)
		}
		sess = control.Session{
			ID: id, TenantID: tenantID, EndpointID: endpointID, Family: fam.ID,
			State: control.StateRunning, StartedAt: at,
		}
		return nil
	})
	return sess, err
}

// ListSessions returns sessions on one endpoint, oldest first.
func (db *DB) ListSessions(ctx context.Context, tenantID, endpointID string) ([]control.Session, error) {
	if err := checkUUID(endpointID); err != nil {
		return nil, err
	}
	var out []control.Session
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		if err := endpointExists(ctx, tx, endpointID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id::text, tenant_id::text, endpoint_id::text, family, state, end_reason, started_at, ended_at
			FROM harness_sessions
			WHERE endpoint_id = $1
			ORDER BY started_at ASC, id ASC`, endpointID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var s control.Session
			if err := rows.Scan(&s.ID, &s.TenantID, &s.EndpointID, &s.Family, &s.State, &s.EndReason, &s.StartedAt, &s.EndedAt); err != nil {
				return err
			}
			out = append(out, s)
		}
		return rows.Err()
	})
	if out == nil {
		out = []control.Session{}
	}
	return out, err
}

func endpointExists(ctx context.Context, tx pgx.Tx, id string) error {
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM endpoints WHERE id = $1`, id).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
