package local

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/SYProds/agent-governance/endpoint/agent/enforce"
	"github.com/SYProds/agent-governance/services/policy"
)

// Usage is one spend observation. Cost is what the harness itself computed
// from its own price table: an estimate, not an invoice, and zero or
// meaningless for subscription plans.
type Usage struct {
	Key          string    `json:"key"` // claude-code: session id (cumulative); opencode: message id
	SessionID    string    `json:"session_id"`
	Harness      string    `json:"harness"`
	Model        string    `json:"model,omitempty"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
	CacheRead    int64     `json:"cache_read_tokens"`
	CacheWrite   int64     `json:"cache_write_tokens"`
	CostUSD      float64   `json:"cost_usd"`
	Source       string    `json:"source"`
	At           time.Time `json:"at"`
}

// Budget is ~/.agov/budget.json. Zero means no cap.
// Token caps count every token the harness reported (input, output, cache
// reads and writes); they need no price table, so they work mid-session.
type Budget struct {
	SessionUSD    float64 `json:"session_usd,omitempty"`
	DailyUSD      float64 `json:"daily_usd,omitempty"`
	SessionTokens int64   `json:"session_tokens,omitempty"`
	DailyTokens   int64   `json:"daily_tokens,omitempty"`
}

const spendSchema = `
CREATE TABLE IF NOT EXISTS usage (
  key TEXT PRIMARY KEY, session TEXT NOT NULL, harness TEXT NOT NULL, model TEXT NOT NULL,
  input INTEGER NOT NULL, output INTEGER NOT NULL, cache_read INTEGER NOT NULL, cache_write INTEGER NOT NULL,
  cost_usd REAL NOT NULL, source TEXT NOT NULL, at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS usage_session ON usage(session);
CREATE TABLE IF NOT EXISTS spend_alerts (k TEXT PRIMARY KEY, at INTEGER NOT NULL);
`

// Spend is the durable usage table, in the same SQLite file as the ledger
// so it survives restarts with it.
type Spend struct{ db *sql.DB }

// OpenSpend opens the usage table in path.
func OpenSpend(path string) (*Spend, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(spendSchema); err != nil {
		_ = db.Close()
		return nil, err
	}
	return &Spend{db: db}, nil
}

func (s *Spend) Close() error { return s.db.Close() }

// Record upserts one observation by key.
func (s *Spend) Record(ctx context.Context, u Usage) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO usage(key,session,harness,model,input,output,cache_read,cache_write,cost_usd,source,at)
VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(key) DO UPDATE SET model=excluded.model,input=excluded.input,output=excluded.output,
cache_read=excluded.cache_read,cache_write=excluded.cache_write,cost_usd=excluded.cost_usd,source=excluded.source,at=excluded.at`,
		u.Key, u.SessionID, u.Harness, u.Model, u.InputTokens, u.OutputTokens, u.CacheRead, u.CacheWrite, u.CostUSD, u.Source, u.At.UTC().UnixNano())
	return err
}

// SessionTotal is the summed usage of one session.
type SessionTotal struct {
	SessionID    string  `json:"session_id"`
	Harness      string  `json:"harness"`
	Model        string  `json:"model"`
	InputTokens  int64   `json:"input_tokens"`
	OutputTokens int64   `json:"output_tokens"`
	CostUSD      float64 `json:"cost_usd"`
	Source       string  `json:"source"`
	LastAt       int64   `json:"-"`
}

// Sessions sums usage per session, newest first.
func (s *Spend) Sessions(ctx context.Context) ([]SessionTotal, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT session, harness, MAX(model), SUM(input), SUM(output), SUM(cost_usd), MAX(source), MAX(at)
FROM usage GROUP BY session, harness ORDER BY MAX(at) DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SessionTotal
	for rows.Next() {
		var t SessionTotal
		if err := rows.Scan(&t.SessionID, &t.Harness, &t.Model, &t.InputTokens, &t.OutputTokens, &t.CostUSD, &t.Source, &t.LastAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Total is cost and tokens for one scope.
type Total struct {
	USD    float64
	Tokens int64
}

const tokenSum = `COALESCE(SUM(input+output+cache_read+cache_write),0)`

// Totals returns the session's and today's totals (sessions with any usage
// recorded since local midnight; a session that started yesterday counts in
// full: an approximation, stated in agov spend).
func (s *Spend) Totals(ctx context.Context, session string, now time.Time) (sess, day Total, err error) {
	if err = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(cost_usd),0), `+tokenSum+` FROM usage WHERE session=?`, session).Scan(&sess.USD, &sess.Tokens); err != nil {
		return
	}
	y, m, d := now.Local().Date()
	midnight := time.Date(y, m, d, 0, 0, 0, 0, time.Local).UnixNano()
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(SUM(cost_usd),0), `+tokenSum+` FROM usage WHERE session IN (SELECT session FROM usage WHERE at >= ?)`, midnight).Scan(&day.USD, &day.Tokens)
	return
}

// alertOnce reports whether k was not alerted before, and marks it.
func (s *Spend) alertOnce(ctx context.Context, k string, now time.Time) bool {
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO spend_alerts(k,at) VALUES(?,?)`, k, now.UnixNano())
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// LoadBudget reads budget.json; a missing file is no budget.
func LoadBudget(h Home) (Budget, error) {
	raw, err := os.ReadFile(h.Budget())
	if errors.Is(err, os.ErrNotExist) {
		return Budget{}, nil
	}
	if err != nil {
		return Budget{}, err
	}
	var b Budget
	if err := json.Unmarshal(raw, &b); err != nil {
		return Budget{}, fmt.Errorf("budget.json: %w", err)
	}
	return b, nil
}

// SaveBudget writes budget.json.
func SaveBudget(h Home, b Budget) error {
	if err := h.Ensure(); err != nil {
		return err
	}
	body, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(h.Budget(), append(body, '\n'), 0o600)
}

// SpendCheck warns at 80% of a cap (once, in the ledger) and holds tool
// calls at 100% until a named approval. It reads only what the harness has
// reported so far, so it lags the real spend by the current turn.
type SpendCheck struct {
	Home    Home
	Harness string
	Ledger  *Ledger
	Now     func() time.Time
}

func (c *SpendCheck) Name() string { return "spend" }

func (c *SpendCheck) Check(ctx context.Context, p enforce.Proposal) (policy.Effect, string, error) {
	b, err := LoadBudget(c.Home)
	if err != nil {
		return "", "", err
	}
	if b.SessionUSD <= 0 && b.DailyUSD <= 0 && b.SessionTokens <= 0 && b.DailyTokens <= 0 {
		return "", "", nil
	}
	sp, err := OpenSpend(c.Home.Ledger())
	if err != nil {
		return "", "", err
	}
	defer func() { _ = sp.Close() }()
	now := time.Now()
	if c.Now != nil {
		now = c.Now()
	}
	sess, day, err := sp.Totals(ctx, p.SessionID, now)
	if err != nil {
		return "", "", err
	}
	type scope struct {
		name, unit string
		used, capv float64
		key        string
	}
	dayKey := "day:" + now.Local().Format("2006-01-02")
	scopes := []scope{
		{"session", "usd", sess.USD, b.SessionUSD, "session:" + p.SessionID},
		{"daily", "usd", day.USD, b.DailyUSD, dayKey},
		{"session", "tokens", float64(sess.Tokens), float64(b.SessionTokens), "session-tokens:" + p.SessionID},
		{"daily", "tokens", float64(day.Tokens), float64(b.DailyTokens), dayKey + ":tokens"},
	}
	show := func(sc scope, v float64) string {
		if sc.unit == "usd" {
			return fmt.Sprintf("$%.4f", v)
		}
		return fmt.Sprintf("%.0f tokens", v)
	}
	for _, sc := range scopes {
		if sc.capv <= 0 {
			continue
		}
		if sc.used >= sc.capv {
			return policy.EffectHold, fmt.Sprintf("%s budget reached: %s of %s (harness-reported)", sc.name, show(sc, sc.used), show(sc, sc.capv)), nil
		}
		if sc.used >= 0.8*sc.capv && sp.alertOnce(ctx, "warn80:"+sc.key, now) && c.Ledger != nil {
			body, _ := json.Marshal(map[string]any{"scope": sc.name, "unit": sc.unit, "used": sc.used, "cap": sc.capv, "session_id": p.SessionID})
			_ = c.Ledger.Append(ctx, TenantID, "agov-hook:"+c.Harness, "spend.warn", sc.key, body, now)
		}
	}
	return "", "", nil
}

// costState is the record Claude Code appends to its session transcript with
// its own running cost estimate (seen in 2.1.347).
type costState struct {
	Type         string  `json:"type"`
	SessionID    string  `json:"sessionId"`
	TotalCostUSD float64 `json:"totalCostUSD"`
	ModelUsage   map[string]struct {
		InputTokens              int64 `json:"inputTokens"`
		OutputTokens             int64 `json:"outputTokens"`
		CacheReadInputTokens     int64 `json:"cacheReadInputTokens"`
		CacheCreationInputTokens int64 `json:"cacheCreationInputTokens"`
	} `json:"modelUsage"`
}

type transcriptLine struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	Message   struct {
		ID    string `json:"id"`
		Model string `json:"model"`
		Usage *struct {
			Input      int64 `json:"input_tokens"`
			Output     int64 `json:"output_tokens"`
			CacheRead  int64 `json:"cache_read_input_tokens"`
			CacheWrite int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// ClaudeTranscriptUsage reads a Claude Code transcript. Tokens are the sum
// of the API-reported usage of each distinct assistant message (written
// about a second after the response, so the newest turn may be missing).
// Cost is Claude Code's own estimate from its last cost-state record; that
// record is written at the end of a print-mode session, so mid-session the
// cost is unknown (0) and token caps are the ones that act.
func ClaudeTranscriptUsage(path string) (Usage, bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return Usage{}, false, nil
	}
	if err != nil {
		return Usage{}, false, err
	}
	defer func() { _ = f.Close() }()
	var last *costState
	u := Usage{Harness: "claude-code"}
	seen := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		switch {
		case bytes.Contains(line, []byte(`"cost-state"`)):
			var cs costState
			if json.Unmarshal(line, &cs) == nil && cs.Type == "cost-state" {
				last = &cs
			}
		case bytes.Contains(line, []byte(`"usage"`)) && bytes.Contains(line, []byte(`"assistant"`)):
			var tl transcriptLine
			if json.Unmarshal(line, &tl) != nil || tl.Type != "assistant" || tl.Message.Usage == nil || seen[tl.Message.ID] {
				continue
			}
			seen[tl.Message.ID] = true
			if tl.SessionID != "" {
				u.SessionID = tl.SessionID
			}
			if tl.Message.Model != "" {
				u.Model = tl.Message.Model
			}
			u.InputTokens += tl.Message.Usage.Input
			u.OutputTokens += tl.Message.Usage.Output
			u.CacheRead += tl.Message.Usage.CacheRead
			u.CacheWrite += tl.Message.Usage.CacheWrite
		}
	}
	if err := sc.Err(); err != nil {
		return Usage{}, false, err
	}
	u.Source = "claude-code transcript usage (tokens); no cost reported yet"
	if last != nil {
		u.SessionID = last.SessionID
		u.CostUSD = last.TotalCostUSD
		u.Source = "claude-code transcript cost-state (harness estimate)"
		var in, out, cr, cw int64
		for model, mu := range last.ModelUsage {
			if u.Model == "" {
				u.Model = model
			}
			in, out, cr, cw = in+mu.InputTokens, out+mu.OutputTokens, cr+mu.CacheReadInputTokens, cw+mu.CacheCreationInputTokens
		}
		if in+out+cr+cw >= u.InputTokens+u.OutputTokens+u.CacheRead+u.CacheWrite {
			u.InputTokens, u.OutputTokens, u.CacheRead, u.CacheWrite = in, out, cr, cw
		}
	}
	if u.SessionID == "" || len(seen) == 0 && last == nil {
		return Usage{}, false, nil
	}
	u.Key = "claude-code:" + u.SessionID
	return u, true, nil
}
