package local

import (
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/SYProds/agent-governance/contracts/redact"
	auditlog "github.com/SYProds/agent-governance/services/audit"
	_ "modernc.org/sqlite" // pure-Go driver, no cgo
)

// Ledger is the local tamper-evident record: one SQLite table holding a
// services/audit hash chain. Every payload is redacted before it is sealed,
// so the stored bytes are the hashed bytes and no raw secret is written.
//
// Tamper-evident, not tamper-proof: whoever can write the file can rewrite
// the whole chain with fresh hashes. See docs/threat-model.md.
type Ledger struct {
	db *sql.DB
}

// Record is one ledger row in export form.
type Record struct {
	Seq      int64     `json:"seq"`
	ID       string    `json:"id"`
	At       time.Time `json:"at"`
	Actor    string    `json:"actor"`
	Action   string    `json:"action"`
	Target   string    `json:"target"`
	Payload  string    `json:"payload"`
	PrevHash string    `json:"prev_hash"`
	Hash     string    `json:"hash"`
}

const schema = `
CREATE TABLE IF NOT EXISTS ledger (
  seq       INTEGER PRIMARY KEY,
  id        TEXT NOT NULL UNIQUE,
  tenant    TEXT NOT NULL,
  ts        INTEGER NOT NULL,
  actor     TEXT NOT NULL,
  action    TEXT NOT NULL,
  target    TEXT NOT NULL,
  payload   BLOB NOT NULL,
  prev_hash TEXT NOT NULL,
  hash      TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS ledger_target ON ledger(target);
CREATE TABLE IF NOT EXISTS meta (k TEXT PRIMARY KEY, v TEXT NOT NULL);
`

// OpenLedger opens or creates the ledger at path.
func OpenLedger(path string) (*Ledger, error) {
	dsn := "file:" + path + "?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(FULL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ledger schema: %w", err)
	}
	return &Ledger{db: db}, nil
}

// Close releases the database.
func (l *Ledger) Close() error { return l.db.Close() }

// Append redacts payload, seals it onto the chain, and commits. Concurrent
// hook processes serialise on SQLite's write lock (BEGIN IMMEDIATE).
// It implements contracts/audit.Writer.
func (l *Ledger) Append(ctx context.Context, tenantID, actor, action, target string, payload []byte, at time.Time) error {
	clean, err := redact.JSON(payload)
	if err != nil {
		return fmt.Errorf("ledger redact: %w", err)
	}
	conn, err := l.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	prev := auditlog.GenesisPrev
	seq := int64(1)
	var lastSeq int64
	var lastHash string
	err = conn.QueryRowContext(ctx, "SELECT seq, hash FROM ledger ORDER BY seq DESC LIMIT 1").Scan(&lastSeq, &lastHash)
	switch {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return err
	default:
		h, err := decodeHash(lastHash)
		if err != nil {
			return err
		}
		prev, seq = h, lastSeq+1
	}
	entry, err := auditlog.Seal(tenantID, seq, prev, auditlog.Input{
		Actor:      actor,
		Action:     action,
		Target:     redact.Text(target),
		Payload:    clean,
		TSUnixNano: at.UTC().UnixNano(),
	})
	if err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx,
		`INSERT INTO ledger(seq,id,tenant,ts,actor,action,target,payload,prev_hash,hash) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		entry.ChainSeq, entry.ID, entry.TenantID, entry.TSUnixNano, entry.Actor, entry.Action, entry.Target,
		entry.Payload, auditlog.Hex(entry.PrevHash), auditlog.Hex(entry.Hash))
	if err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx,
		`INSERT INTO meta(k,v) VALUES('high_water',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v WHERE CAST(excluded.v AS INTEGER) > CAST(meta.v AS INTEGER)`,
		fmt.Sprint(entry.ChainSeq)); err != nil {
		return err
	}
	if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
		return err
	}
	committed = true
	return nil
}

// Entries reads the whole chain in order.
func (l *Ledger) Entries(ctx context.Context) ([]auditlog.Entry, error) {
	rows, err := l.db.QueryContext(ctx, `SELECT seq,id,tenant,ts,actor,action,target,payload,prev_hash,hash FROM ledger ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []auditlog.Entry
	for rows.Next() {
		var e auditlog.Entry
		var prev, sum string
		if err := rows.Scan(&e.ChainSeq, &e.ID, &e.TenantID, &e.TSUnixNano, &e.Actor, &e.Action, &e.Target, &e.Payload, &prev, &sum); err != nil {
			return nil, err
		}
		if e.PrevHash, err = decodeHash(prev); err != nil {
			return nil, err
		}
		if e.Hash, err = decodeHash(sum); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// VerifyResult is what agov verify reports.
type VerifyResult struct {
	OK        bool   `json:"ok"`
	Entries   int    `json:"entries"`
	HighWater int64  `json:"high_water"`
	Head      string `json:"head,omitempty"`
	Problem   string `json:"problem,omitempty"`
}

// Verify checks every link, and that the chain is not shorter than the
// highest sequence number ever committed (a truncation of the tail).
func (l *Ledger) Verify(ctx context.Context) (VerifyResult, error) {
	entries, err := l.Entries(ctx)
	if err != nil {
		return VerifyResult{}, err
	}
	res := VerifyResult{OK: true, Entries: len(entries)}
	var hw string
	err = l.db.QueryRowContext(ctx, "SELECT v FROM meta WHERE k='high_water'").Scan(&hw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return VerifyResult{}, err
	}
	if hw != "" {
		_, _ = fmt.Sscan(hw, &res.HighWater)
	}
	if n := len(entries); n > 0 {
		res.Head = auditlog.Hex(entries[n-1].Hash)
	}
	if err := auditlog.Verify(entries); err != nil {
		res.OK = false
		res.Problem = err.Error()
		return res, nil
	}
	if res.HighWater > int64(len(entries)) {
		res.OK = false
		res.Problem = fmt.Sprintf("ledger truncated: %d entries, but seq %d was committed", len(entries), res.HighWater)
	}
	return res, nil
}

// Records returns entries in export form, optionally filtered by target or
// action prefix.
func (l *Ledger) Records(ctx context.Context, target, actionPrefix string) ([]Record, error) {
	entries, err := l.Entries(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Record, 0, len(entries))
	for _, e := range entries {
		if target != "" && e.Target != target {
			continue
		}
		if actionPrefix != "" && !strings.HasPrefix(e.Action, actionPrefix) {
			continue
		}
		out = append(out, Record{
			Seq: e.ChainSeq, ID: e.ID, At: time.Unix(0, e.TSUnixNano).UTC(), Actor: e.Actor,
			Action: e.Action, Target: e.Target, Payload: string(e.Payload),
			PrevHash: auditlog.Hex(e.PrevHash), Hash: auditlog.Hex(e.Hash),
		})
	}
	return out, nil
}

func decodeHash(s string) ([32]byte, error) {
	var out [32]byte
	raw, err := hex.DecodeString(s)
	if err != nil || len(raw) != 32 {
		return out, errors.New("ledger hash is not 32 bytes")
	}
	copy(out[:], raw)
	return out, nil
}
