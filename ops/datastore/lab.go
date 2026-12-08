package datastore

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Config is one lab run. AdminDSN is a superuser URL and must not be logged.
type Config struct {
	AdminDSN           string
	Database           string
	RedisAddr          string
	SeedRows           int
	LoadConcurrency    int
	LoadDuration       time.Duration
	MigrateConcurrency int
	Hold               time.Duration
	ExplainRuns        int
	UsePgBouncer       bool
}

// Summary is the measured outcome of one lab run.
type Summary struct {
	PostgresVersion    string          `json:"postgres_version"`
	MeasuredAt         string          `json:"measured_at"`
	Database           string          `json:"database"`
	SeedRows           int             `json:"seed_rows"`
	ExplainMatchedRows int64           `json:"explain_matched_rows"`
	ExplainBeforeMS    float64         `json:"explain_before_ms"`
	ExplainAfterMS     float64         `json:"explain_after_ms"`
	ExplainPartMS      float64         `json:"explain_partition_ms"`
	ExplainBeforeNode  string          `json:"explain_before_node"`
	ExplainAfterNode   string          `json:"explain_after_node"`
	ExplainPartNode    string          `json:"explain_partition_node"`
	LoadAudit          LoadResult      `json:"load_audit_ingest"`
	LoadSpend          LoadResult      `json:"load_spend_events"`
	PgBouncerRan       bool            `json:"pgbouncer_ran"`
	PgBouncerNote      string          `json:"pgbouncer_note,omitempty"`
	PgBouncerPoolSize  int             `json:"pgbouncer_pool_size,omitempty"`
	LoadPgBouncer      LoadResult      `json:"load_pgbouncer"`
	RedisRan           bool            `json:"redis_ran"`
	RedisNote          string          `json:"redis_note,omitempty"`
	Redis              LoadResult      `json:"redis_endpoint_events"`
	Migration          MigrationResult `json:"migration"`
	ExplainBefore      string          `json:"-"`
	ExplainAfter       string          `json:"-"`
	ExplainPartition   string          `json:"-"`
}

// Run recreates the lab database and measures indexing, ingestion, the
// online migration, PgBouncer, and Redis. It leaves the database in place.
func Run(ctx context.Context, cfg Config) (Summary, error) {
	if cfg.Database == "" {
		cfg.Database = "governance_scale"
	}
	if cfg.SeedRows == 0 {
		cfg.SeedRows = 200000
	}
	if cfg.LoadConcurrency == 0 {
		cfg.LoadConcurrency = 16
	}
	if cfg.LoadDuration == 0 {
		cfg.LoadDuration = 10 * time.Second
	}
	if cfg.MigrateConcurrency == 0 {
		cfg.MigrateConcurrency = 8
	}
	if cfg.Hold == 0 {
		cfg.Hold = 500 * time.Millisecond
	}
	if cfg.ExplainRuns == 0 {
		cfg.ExplainRuns = 3
	}
	if cfg.RedisAddr == "" {
		cfg.RedisAddr = "127.0.0.1:6379"
	}

	dsn, err := RecreateDatabase(ctx, cfg.AdminDSN, cfg.Database)
	if err != nil {
		return Summary{}, err
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return Summary{}, err
	}
	defer func() { _ = conn.Close(ctx) }()

	version, err := PostgresVersion(ctx, conn)
	if err != nil {
		return Summary{}, err
	}
	now := time.Now().UTC()
	if err := ApplySchema(ctx, conn, now); err != nil {
		return Summary{}, err
	}
	plan, err := SeedSpend(ctx, conn, cfg.SeedRows, now)
	if err != nil {
		return Summary{}, err
	}
	if err := Analyze(ctx, conn, "spend_events"); err != nil {
		return Summary{}, err
	}
	if err := Analyze(ctx, conn, "spend_events_part"); err != nil {
		return Summary{}, err
	}

	args := []any{plan.Tenant, plan.Model, plan.From, plan.To}
	var matched int64
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM spend_events WHERE tenant_id = $1 AND model = $2 AND occurred_at >= $3 AND occurred_at < $4`, args...).Scan(&matched); err != nil {
		return Summary{}, err
	}
	if matched == 0 {
		return Summary{}, fmt.Errorf("explain predicate matched 0 rows")
	}
	beforeText, beforeLast, err := ExplainWarm(ctx, conn, cfg.ExplainRuns, SpendQuery, args...)
	if err != nil {
		return Summary{}, fmt.Errorf("explain before: %w", err)
	}
	if _, err := conn.Exec(ctx, SpendIndexDDL); err != nil {
		return Summary{}, fmt.Errorf("create index: %w", err)
	}
	if _, err := conn.Exec(ctx, SpendPartIndexDDL); err != nil {
		return Summary{}, fmt.Errorf("create partition index: %w", err)
	}
	if _, err := conn.Exec(ctx, AuditIndexDDL); err != nil {
		return Summary{}, fmt.Errorf("create audit index: %w", err)
	}
	if err := Analyze(ctx, conn, "spend_events"); err != nil {
		return Summary{}, err
	}
	if err := Analyze(ctx, conn, "spend_events_part"); err != nil {
		return Summary{}, err
	}
	afterText, afterLast, err := ExplainWarm(ctx, conn, cfg.ExplainRuns, SpendQuery, args...)
	if err != nil {
		return Summary{}, fmt.Errorf("explain after: %w", err)
	}
	partText, partLast, err := ExplainWarm(ctx, conn, cfg.ExplainRuns, SpendPartQuery, args...)
	if err != nil {
		return Summary{}, fmt.Errorf("explain partition: %w", err)
	}
	_ = conn.Close(ctx)

	beforeMS, _ := LastExecutionTimeMS(beforeLast)
	afterMS, _ := LastExecutionTimeMS(afterLast)
	partMS, _ := LastExecutionTimeMS(partLast)
	summary := Summary{
		PostgresVersion:    version,
		MeasuredAt:         now.Format(time.RFC3339),
		Database:           cfg.Database,
		SeedRows:           plan.Rows,
		ExplainMatchedRows: matched,
		ExplainBeforeMS:    beforeMS,
		ExplainAfterMS:     afterMS,
		ExplainPartMS:      partMS,
		ExplainBeforeNode:  FirstScanNode(beforeLast),
		ExplainAfterNode:   FirstScanNode(afterLast),
		ExplainPartNode:    FirstScanNode(partLast),
		ExplainBefore:      header(version, plan, "no secondary index") + beforeText,
		ExplainAfter:       header(version, plan, SpendIndex+" on (tenant_id, model, occurred_at)") + afterText,
		ExplainPartition:   header(version, plan, "partitioned by month, index on (tenant_id, model, occurred_at)") + partText,
	}

	audit, err := LoadInsert(ctx, dsn, "audit_ingest", AuditInsertSQL, cfg.LoadConcurrency, cfg.LoadDuration, false, AuditArgs)
	if err != nil {
		return summary, err
	}
	summary.LoadAudit = audit
	spend, err := LoadInsert(ctx, dsn, "spend_events", SpendInsertSQL, cfg.LoadConcurrency, cfg.LoadDuration, false, SpendArgs)
	if err != nil {
		return summary, err
	}
	summary.LoadSpend = spend

	migration, err := RunMigration(ctx, dsn, MigrateConfig{Concurrency: cfg.MigrateConcurrency, Hold: cfg.Hold})
	if err != nil {
		return summary, err
	}
	summary.Migration = migration

	if cfg.UsePgBouncer {
		bouncer, berr := StartBouncer(ctx, dsn)
		if berr != nil {
			summary.PgBouncerRan = false
			summary.PgBouncerNote = berr.Error()
		} else {
			summary.PgBouncerRan = true
			summary.PgBouncerPoolSize = 8
			pooled, lerr := LoadInsert(ctx, bouncer.DSN(), "audit_ingest_pgbouncer", AuditInsertSQL, cfg.LoadConcurrency, cfg.LoadDuration, true, AuditArgs)
			bouncer.Close()
			if lerr != nil {
				summary.PgBouncerRan = false
				summary.PgBouncerNote = lerr.Error()
			} else {
				summary.LoadPgBouncer = pooled
			}
		}
	} else {
		summary.PgBouncerNote = "not requested"
	}

	redis, rerr := RedisLoad(ctx, cfg.RedisAddr, cfg.LoadConcurrency, cfg.LoadDuration)
	if rerr != nil {
		summary.RedisRan = false
		summary.RedisNote = rerr.Error()
	} else {
		summary.RedisRan = true
		summary.Redis = redis
	}
	return summary, nil
}

func header(version string, plan SeedPlan, index string) string {
	return fmt.Sprintf("postgres: %s\nrows: %d\npredicate: tenant %s model %s occurred_at [%s, %s)\nindex: %s\nwarm_run: last of the runs below\n\n",
		version, plan.Rows, plan.Tenant, plan.Model,
		plan.From.Format(time.RFC3339), plan.To.Format(time.RFC3339), index)
}
