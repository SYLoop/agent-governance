package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yansigit/agent-governance/services/audit"
)

// AuditFilter selects a slice of one tenant's chain. Zero times are unbounded.
type AuditFilter struct {
	Actor         string
	Action        string
	Target        string
	SinceUnixNano int64
	UntilUnixNano int64
	Limit         int
}

// Append writes one event onto the tenant chain.
func (db *DB) Append(ctx context.Context, tenantID, actor, action, target string, payload []byte, at time.Time) error {
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return err
	}
	action = strings.TrimSpace(action)
	target = strings.TrimSpace(target)
	if action == "" || target == "" {
		return fmt.Errorf("%w: audit", ErrInvalid)
	}
	at = at.UTC()
	return db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		return appendAuditRaw(ctx, tx, tenantID, actor, action, target, payload, at)
	})
}

// ListAudit returns entries newest last, up to the filter limit.
func (db *DB) ListAudit(ctx context.Context, tenantID string, f AuditFilter) ([]audit.Entry, error) {
	if f.Limit <= 0 || f.Limit > 10000 {
		f.Limit = 1000
	}
	var out []audit.Entry
	err := db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		query := `
			SELECT id::text, tenant_id::text, chain_seq, ts_unix_nano, actor, action, target,
			       payload_canon, prev_hash, hash
			FROM audit_log WHERE tenant_id = $1`
		args := []any{tenantID}
		if f.Actor != "" {
			args = append(args, f.Actor)
			query += fmt.Sprintf(" AND actor = $%d", len(args))
		}
		if f.Action != "" {
			args = append(args, f.Action)
			query += fmt.Sprintf(" AND action = $%d", len(args))
		}
		if f.Target != "" {
			args = append(args, f.Target)
			query += fmt.Sprintf(" AND target = $%d", len(args))
		}
		if f.SinceUnixNano > 0 {
			args = append(args, f.SinceUnixNano)
			query += fmt.Sprintf(" AND ts_unix_nano >= $%d", len(args))
		}
		if f.UntilUnixNano > 0 {
			args = append(args, f.UntilUnixNano)
			query += fmt.Sprintf(" AND ts_unix_nano <= $%d", len(args))
		}
		args = append(args, f.Limit)
		query += fmt.Sprintf(" ORDER BY chain_seq ASC LIMIT $%d", len(args))
		rows, err := tx.Query(ctx, query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			entry, err := scanEntry(rows)
			if err != nil {
				return err
			}
			out = append(out, entry)
		}
		return rows.Err()
	})
	if out == nil {
		out = []audit.Entry{}
	}
	return out, err
}

// VerifyAudit loads the tenant chain and checks every link.
func (db *DB) VerifyAudit(ctx context.Context, tenantID string) error {
	return db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		entries, err := loadChain(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		return audit.Verify(entries)
	})
}

// ExportAudit writes JSONL or CSV for the current chain, then appends an
// audit.export event that is not part of the exported snapshot.
func (db *DB) ExportAudit(ctx context.Context, tenantID, actor, format string, at time.Time) ([]byte, audit.Proof, error) {
	format = strings.ToLower(strings.TrimSpace(format))
	if format == "" {
		format = "jsonl"
	}
	if format != "jsonl" && format != "csv" {
		return nil, audit.Proof{}, fmt.Errorf("%w: format", ErrInvalid)
	}
	var err error
	actor, err = cleanActor(actor)
	if err != nil {
		return nil, audit.Proof{}, err
	}
	at = at.UTC()
	var (
		body  []byte
		proof audit.Proof
	)
	err = db.withTenant(ctx, tenantID, func(tx pgx.Tx) error {
		entries, err := loadChain(ctx, tx, tenantID)
		if err != nil {
			return err
		}
		if format == "csv" {
			body, proof, err = audit.ExportCSV(entries)
		} else {
			body, proof, err = audit.ExportJSONL(entries)
		}
		if err != nil {
			return err
		}
		return appendAudit(ctx, tx, tenantID, actor, "audit.export", tenantID, map[string]any{
			"format": format, "count": proof.Count, "head": proof.HeadHash,
		}, at)
	})
	if err != nil {
		return nil, audit.Proof{}, err
	}
	return body, proof, nil
}

func appendAudit(ctx context.Context, tx pgx.Tx, tenantID, actor, action, target string, payload any, at time.Time) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return appendAuditRaw(ctx, tx, tenantID, actor, action, target, raw, at)
}

func appendAuditRaw(ctx context.Context, tx pgx.Tx, tenantID, actor, action, target string, payload []byte, at time.Time) error {
	canon, err := canonicalJSON(payload)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, lockKey(tenantID)); err != nil {
		return err
	}
	var (
		seq  int64
		prev []byte
	)
	err = tx.QueryRow(ctx, `
		SELECT chain_seq, hash FROM audit_log
		WHERE tenant_id = $1
		ORDER BY chain_seq DESC
		LIMIT 1`, tenantID).Scan(&seq, &prev)
	var prevHash [32]byte
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		seq = 0
	} else {
		if len(prev) != 32 {
			return audit.ErrTampered
		}
		copy(prevHash[:], prev)
	}
	at = at.UTC()
	entry, err := audit.Seal(tenantID, seq+1, prevHash, audit.Input{
		ID:         newUUID(),
		Actor:      actor,
		Action:     action,
		Target:     target,
		Payload:    canon,
		TSUnixNano: at.UnixNano(),
	})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_log (
			id, tenant_id, chain_seq, ts, ts_unix_nano, actor, action, target,
			payload_canon, prev_hash, hash
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
		entry.ID, tenantID, entry.ChainSeq, at, entry.TSUnixNano, entry.Actor, entry.Action, entry.Target,
		string(entry.Payload), entry.PrevHash[:], entry.Hash[:])
	return mapErr(err)
}

func loadChain(ctx context.Context, tx pgx.Tx, tenantID string) ([]audit.Entry, error) {
	rows, err := tx.Query(ctx, `
		SELECT id::text, tenant_id::text, chain_seq, ts_unix_nano, actor, action, target,
		       payload_canon, prev_hash, hash
		FROM audit_log WHERE tenant_id = $1
		ORDER BY chain_seq ASC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []audit.Entry
	for rows.Next() {
		entry, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	if out == nil {
		out = []audit.Entry{}
	}
	return out, rows.Err()
}

func scanEntry(row rowScanner) (audit.Entry, error) {
	var (
		entry audit.Entry
		raw   string
		prev  []byte
		sum   []byte
	)
	if err := row.Scan(&entry.ID, &entry.TenantID, &entry.ChainSeq, &entry.TSUnixNano,
		&entry.Actor, &entry.Action, &entry.Target, &raw, &prev, &sum); err != nil {
		return audit.Entry{}, err
	}
	entry.Payload = []byte(raw)
	if len(prev) != 32 || len(sum) != 32 {
		return audit.Entry{}, audit.ErrTampered
	}
	copy(entry.PrevHash[:], prev)
	copy(entry.Hash[:], sum)
	return entry, nil
}
