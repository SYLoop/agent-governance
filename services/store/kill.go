package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/contracts/redact"
)

const maxReasonLen = 500

// EngageKill inserts an active kill switch, or returns the one already active
// for the same scope without a second audit row.
// The string slice is the endpoint ids whose long-polls should wake.
func (db *DB) EngageKill(ctx context.Context, tenantID, actor, scope, scopeID, reason string, at time.Time) (control.Command, []string, error) {
	scope, err := control.ParseScope(scope)
	if err != nil {
		return control.Command{}, nil, fmt.Errorf("%w: scope", ErrInvalid)
	}
	var actorErr error
	actor, actorErr = cleanActor(actor)
	if actorErr != nil {
		return control.Command{}, nil, actorErr
	}
	reason = strings.TrimSpace(redact.Text(reason))
	if len(reason) > maxReasonLen {
		return control.Command{}, nil, fmt.Errorf("%w: reason", ErrInvalid)
	}
	scopeID = strings.TrimSpace(scopeID)
	if scope == control.ScopeTenant && scopeID == "" {
		scopeID = tenantID
	}
	if scope == control.ScopeTenant && scopeID != tenantID {
		return control.Command{}, nil, fmt.Errorf("%w: scope_id", ErrInvalid)
	}
	if scope != control.ScopeTenant && scopeID == "" {
		return control.Command{}, nil, fmt.Errorf("%w: scope_id", ErrInvalid)
	}
	at = at.UTC()
	var cmd control.Command
	var notify []string
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		targets, err := killTargets(ctx, tx, scope, scopeID)
		if err != nil {
			return err
		}
		notify = targets
		existing, err := findActive(ctx, tx, scope, scopeID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if err == nil {
			cmd = existing
			return nil
		}
		id := newUUID()
		if _, err := tx.Exec(ctx, `
			INSERT INTO kill_switches (
				id, tenant_id, scope, scope_id, reason, actor, issued_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			id, tenantID, scope, scopeID, reason, actor, at); err != nil {
			return mapErr(err)
		}
		for _, ep := range targets {
			if _, err := tx.Exec(ctx, `
				INSERT INTO kill_deliveries (
					id, tenant_id, command_id, endpoint_id, issued_at
				) VALUES ($1, $2, $3, $4, $5)`,
				newUUID(), tenantID, id, ep, at); err != nil {
				return mapErr(err)
			}
		}
		if err := appendAudit(ctx, tx, tenantID, actor, "kill.engage", id, map[string]any{
			"scope": scope, "scope_id": scopeID, "reason": reason,
		}, at); err != nil {
			return err
		}
		cmd = control.Command{
			ID: id, Scope: scope, ScopeID: scopeID, Reason: reason, Actor: actor,
			IssuedAt: at, Created: true,
		}
		return nil
	})
	if errors.Is(err, ErrConflict) {
		return db.loadActive(ctx, tenantID, scope, scopeID)
	}
	if notify == nil {
		notify = []string{}
	}
	return cmd, notify, err
}

// ReleaseKill clears an active switch. A second release does not append another audit row.
func (db *DB) ReleaseKill(ctx context.Context, tenantID, actor, commandID string, at time.Time) (control.Command, []string, error) {
	if err := checkUUID(commandID); err != nil {
		return control.Command{}, nil, err
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return control.Command{}, nil, err
	}
	at = at.UTC()
	var cmd control.Command
	var notify []string
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var released *time.Time
		var releasedBy string
		err := tx.QueryRow(ctx, `
			SELECT id::text, scope, scope_id, reason, actor, issued_at, released_at, released_by
			FROM kill_switches WHERE id = $1`, commandID).Scan(
			&cmd.ID, &cmd.Scope, &cmd.ScopeID, &cmd.Reason, &cmd.Actor, &cmd.IssuedAt, &released, &releasedBy)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		cmd.ReleasedAt = released
		notify, err = killTargets(ctx, tx, cmd.Scope, cmd.ScopeID)
		if err != nil {
			return err
		}
		if released != nil {
			return nil
		}
		tag, err := tx.Exec(ctx, `
			UPDATE kill_switches
			SET released_at = $2, released_by = $3
			WHERE id = $1 AND released_at IS NULL`, commandID, at, actor)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var ts time.Time
			if err := tx.QueryRow(ctx, `SELECT released_at FROM kill_switches WHERE id = $1`, commandID).Scan(&ts); err != nil {
				return err
			}
			cmd.ReleasedAt = &ts
			return nil
		}
		cmd.ReleasedAt = &at
		return appendAudit(ctx, tx, tenantID, actor, "kill.release", commandID, map[string]any{
			"scope": cmd.Scope, "scope_id": cmd.ScopeID,
		}, at)
	})
	if notify == nil {
		notify = []string{}
	}
	return cmd, notify, err
}

// AckKill records that an endpoint applied a command and marks the matching
// running sessions killed. A repeat ack does not append another audit row.
func (db *DB) AckKill(ctx context.Context, tenantID, actor, endpointID, commandID string, reported []string, stoppedAt, at time.Time) (control.Ack, error) {
	if err := checkUUID(endpointID); err != nil {
		return control.Ack{}, err
	}
	if err := checkUUID(commandID); err != nil {
		return control.Ack{}, err
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return control.Ack{}, err
	}
	if len(reported) > 1000 {
		return control.Ack{}, fmt.Errorf("%w: stopped_session_ids", ErrInvalid)
	}
	clean := make([]string, 0, len(reported))
	for _, id := range reported {
		if id == "" {
			continue
		}
		if err := checkUUID(id); err != nil {
			return control.Ack{}, fmt.Errorf("%w: stopped_session_ids", ErrInvalid)
		}
		clean = append(clean, id)
	}
	at = at.UTC()
	if stoppedAt.IsZero() {
		stoppedAt = at
	} else {
		stoppedAt = stoppedAt.UTC()
	}
	var ack control.Ack
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var scope, scopeID string
		var issued time.Time
		var already *time.Time
		err := tx.QueryRow(ctx, `
			SELECT s.scope, s.scope_id, s.issued_at, d.acked_at
			FROM kill_deliveries d
			JOIN kill_switches s ON s.id = d.command_id
			WHERE d.command_id = $1 AND d.endpoint_id = $2`, commandID, endpointID).Scan(
			&scope, &scopeID, &issued, &already)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		ids, err := markSessionsKilled(ctx, tx, scope, scopeID, endpointID, stoppedAt)
		if err != nil {
			return err
		}
		seconds := stoppedAt.Sub(issued).Seconds()
		if seconds < 0 {
			seconds = 0
		}
		ack = control.Ack{
			CommandID: commandID, EndpointID: endpointID, StoppedSessionIDs: ids,
			StoppedAt: stoppedAt, AckedAt: at, Seconds: seconds, First: already == nil,
		}
		if already != nil {
			return nil
		}
		raw, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE kill_deliveries
			SET acked_at = $3, stopped_at = $4, stopped_sessions = $5
			WHERE command_id = $1 AND endpoint_id = $2 AND acked_at IS NULL`,
			commandID, endpointID, at, stoppedAt, string(raw))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			ack.First = false
			return nil
		}
		return appendAudit(ctx, tx, tenantID, actor, "kill.ack", commandID, map[string]any{
			"endpoint_id":          endpointID,
			"scope":                scope,
			"stopped_session_ids":  ids,
			"reported_session_ids": clean,
			"latency_seconds":      seconds,
		}, at)
	})
	return ack, err
}

// ControlView is the snapshot an endpoint polls.
func (db *DB) ControlView(ctx context.Context, tenantID, endpointID string) (control.View, error) {
	if err := checkUUID(endpointID); err != nil {
		return control.View{}, err
	}
	var view control.View
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		if err := endpointExists(ctx, tx, endpointID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id::text, scope, scope_id, issued_at
			FROM kill_switches
			WHERE released_at IS NULL AND (
				(scope = 'tenant' AND scope_id = $1) OR
				(scope = 'endpoint' AND scope_id = $2) OR
				(scope = 'team' AND scope_id <> '' AND scope_id = (
					SELECT team_id FROM endpoints WHERE id = $2::uuid
				))
			)
			ORDER BY issued_at ASC`, tenantID, endpointID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var b control.Block
			if err := rows.Scan(&b.CommandID, &b.Scope, &b.ScopeID, &b.IssuedAt); err != nil {
				return err
			}
			view.Blocks = append(view.Blocks, b)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		cmds, err := tx.Query(ctx, `
			SELECT s.id::text, s.scope, s.scope_id, s.reason, s.actor, s.issued_at
			FROM kill_deliveries d
			JOIN kill_switches s ON s.id = d.command_id
			WHERE d.endpoint_id = $1 AND d.acked_at IS NULL AND s.released_at IS NULL
			ORDER BY s.issued_at ASC, s.id ASC`, endpointID)
		if err != nil {
			return err
		}
		defer cmds.Close()
		for cmds.Next() {
			var c control.Command
			if err := cmds.Scan(&c.ID, &c.Scope, &c.ScopeID, &c.Reason, &c.Actor, &c.IssuedAt); err != nil {
				return err
			}
			view.Commands = append(view.Commands, c)
		}
		return cmds.Err()
	})
	view.AsOf = time.Now().UTC()
	if view.Blocks == nil {
		view.Blocks = []control.Block{}
	}
	if view.Commands == nil {
		view.Commands = []control.Command{}
	}
	return view, err
}

// ListKills returns the tenant's kill switches, oldest first.
func (db *DB) ListKills(ctx context.Context, tenantID string) ([]control.Command, error) {
	var out []control.Command
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT id::text, scope, scope_id, reason, actor, issued_at, released_at
			FROM kill_switches
			ORDER BY issued_at ASC, id ASC
			LIMIT 200`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c control.Command
			if err := rows.Scan(&c.ID, &c.Scope, &c.ScopeID, &c.Reason, &c.Actor, &c.IssuedAt, &c.ReleasedAt); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	if out == nil {
		out = []control.Command{}
	}
	return out, err
}

func (db *DB) loadActive(ctx context.Context, tenantID, scope, scopeID string) (control.Command, []string, error) {
	var cmd control.Command
	var notify []string
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		var err error
		cmd, err = findActive(ctx, tx, scope, scopeID)
		if err != nil {
			return err
		}
		notify, err = killTargets(ctx, tx, scope, scopeID)
		return err
	})
	if errors.Is(err, ErrNotFound) {
		return control.Command{}, nil, ErrConflict
	}
	if notify == nil {
		notify = []string{}
	}
	return cmd, notify, err
}

func findActive(ctx context.Context, tx pgx.Tx, scope, scopeID string) (control.Command, error) {
	var cmd control.Command
	err := tx.QueryRow(ctx, `
		SELECT id::text, scope, scope_id, reason, actor, issued_at, released_at
		FROM kill_switches
		WHERE scope = $1 AND scope_id = $2 AND released_at IS NULL`, scope, scopeID).Scan(
		&cmd.ID, &cmd.Scope, &cmd.ScopeID, &cmd.Reason, &cmd.Actor, &cmd.IssuedAt, &cmd.ReleasedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return control.Command{}, ErrNotFound
	}
	if err != nil {
		return control.Command{}, err
	}
	return cmd, nil
}

func killTargets(ctx context.Context, tx pgx.Tx, scope, scopeID string) ([]string, error) {
	switch scope {
	case control.ScopeTenant:
		rows, err := tx.Query(ctx, `SELECT id::text FROM endpoints ORDER BY id`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		if ids == nil {
			ids = []string{}
		}
		return ids, rows.Err()
	case control.ScopeTeam:
		if scopeID == "" {
			return nil, fmt.Errorf("%w: scope_id", ErrInvalid)
		}
		rows, err := tx.Query(ctx, `SELECT id::text FROM endpoints WHERE team_id = $1 ORDER BY id`, scopeID)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			ids = append(ids, id)
		}
		if ids == nil {
			ids = []string{}
		}
		return ids, rows.Err()
	case control.ScopeEndpoint:
		if err := checkUUID(scopeID); err != nil {
			return nil, err
		}
		if err := endpointExists(ctx, tx, scopeID); err != nil {
			return nil, err
		}
		return []string{scopeID}, nil
	case control.ScopeSession:
		if err := checkUUID(scopeID); err != nil {
			return nil, err
		}
		var ep string
		err := tx.QueryRow(ctx, `SELECT endpoint_id::text FROM harness_sessions WHERE id = $1`, scopeID).Scan(&ep)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		if err != nil {
			return nil, err
		}
		return []string{ep}, nil
	default:
		return nil, fmt.Errorf("%w: scope", ErrInvalid)
	}
}

func markSessionsKilled(ctx context.Context, tx pgx.Tx, scope, scopeID, endpointID string, at time.Time) ([]string, error) {
	var (
		rows pgx.Rows
		err  error
	)
	switch scope {
	case control.ScopeSession:
		rows, err = tx.Query(ctx, `
			UPDATE harness_sessions
			SET state = 'killed', end_reason = 'killed', ended_at = $3
			WHERE id = $1 AND endpoint_id = $2 AND state = 'running'
			RETURNING id::text`, scopeID, endpointID, at)
	case control.ScopeEndpoint, control.ScopeTenant, control.ScopeTeam:
		rows, err = tx.Query(ctx, `
			UPDATE harness_sessions
			SET state = 'killed', end_reason = 'killed', ended_at = $2
			WHERE endpoint_id = $1 AND state = 'running'
			RETURNING id::text`, endpointID, at)
	default:
		return nil, fmt.Errorf("%w: scope", ErrInvalid)
	}
	if err != nil {
		return nil, mapErr(err)
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
