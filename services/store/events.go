package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/contracts/redact"
)

const (
	maxEventBatch   = 100
	maxEventPayload = 64 << 10
)

// IngestEvents stores a batch. Payloads are redacted again here so a client
// that bypasses the endpoint agent still cannot persist a matched secret.
// The returned count is the number of new ids. A repeat id is not an error.
func (db *DB) IngestEvents(ctx context.Context, tenantID, endpointID string, events []control.Event, at time.Time) (int, error) {
	if err := checkUUID(endpointID); err != nil {
		return 0, err
	}
	if len(events) == 0 || len(events) > maxEventBatch {
		return 0, fmt.Errorf("%w: events", ErrInvalid)
	}
	at = at.UTC()
	var stored int
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		if err := endpointExists(ctx, tx, endpointID); err != nil {
			return err
		}
		for _, ev := range events {
			if err := checkUUID(ev.ID); err != nil {
				return fmt.Errorf("%w: event id", ErrInvalid)
			}
			if !control.ValidKind(ev.Kind) {
				return fmt.Errorf("%w: kind", ErrInvalid)
			}
			if len(ev.Payload) > maxEventPayload {
				return fmt.Errorf("%w: payload", ErrInvalid)
			}
			if len(ev.Payload) == 0 {
				ev.Payload = []byte("{}")
			}
			red, err := redact.JSON(ev.Payload)
			if err != nil {
				return fmt.Errorf("%w: payload", ErrInvalid)
			}
			if ev.OccurredAt.IsZero() {
				ev.OccurredAt = at
			}
			var sid any
			if ev.SessionID != "" {
				if err := checkUUID(ev.SessionID); err != nil {
					return fmt.Errorf("%w: session_id", ErrInvalid)
				}
				sid = ev.SessionID
			}
			tag, err := tx.Exec(ctx, `
				INSERT INTO session_events (
					id, tenant_id, endpoint_id, session_id, kind, occurred_at, payload, received_at
				) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
				ON CONFLICT (id) DO NOTHING`,
				ev.ID, tenantID, endpointID, sid, ev.Kind, ev.OccurredAt.UTC(), string(red), at)
			if err != nil {
				return mapErr(err)
			}
			stored += int(tag.RowsAffected())
		}
		return nil
	})
	return stored, err
}

// ListEvents returns ingested events for one endpoint, oldest first.
func (db *DB) ListEvents(ctx context.Context, tenantID, endpointID string, limit int) ([]control.Event, error) {
	if err := checkUUID(endpointID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	var out []control.Event
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		if err := endpointExists(ctx, tx, endpointID); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `
			SELECT id::text, endpoint_id::text, session_id::text, kind, occurred_at, payload, received_at
			FROM session_events
			WHERE endpoint_id = $1
			ORDER BY received_at ASC, id ASC
			LIMIT $2`, endpointID, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var ev control.Event
			var sid *string
			var payload string
			if err := rows.Scan(&ev.ID, &ev.EndpointID, &sid, &ev.Kind, &ev.OccurredAt, &payload, &ev.ReceivedAt); err != nil {
				return err
			}
			if sid != nil {
				ev.SessionID = *sid
			}
			ev.Payload = []byte(payload)
			out = append(out, ev)
		}
		return rows.Err()
	})
	if out == nil {
		out = []control.Event{}
	}
	return out, err
}
