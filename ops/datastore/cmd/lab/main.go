package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/yansigit/agent-governance/ops/datastore"
)

func main() {
	out := flag.String("out", "evidence", "directory for measured evidence")
	database := flag.String("database", "governance_scale", "database to recreate for the lab")
	redisAddr := flag.String("redis", "127.0.0.1:6379", "redis address for the endpoint event path")
	seed := flag.Int("seed-rows", 200000, "rows copied into spend_events before EXPLAIN")
	concurrency := flag.Int("concurrency", 16, "load-test and redis concurrency")
	duration := flag.Duration("duration", 10*time.Second, "load-test duration")
	migrateN := flag.Int("migrate-concurrency", 8, "migration demo concurrency")
	hold := flag.Duration("hold", 500*time.Millisecond, "traffic hold inside each migration phase")
	noBouncer := flag.Bool("no-pgbouncer", false, "skip PgBouncer")
	flag.Parse()

	admin := os.Getenv("GOVERNANCE_LAB_ADMIN_URL")
	if admin == "" {
		fmt.Fprintln(os.Stderr, "GOVERNANCE_LAB_ADMIN_URL is required")
		os.Exit(2)
	}
	summary, err := datastore.Run(context.Background(), datastore.Config{
		AdminDSN:           admin,
		Database:           *database,
		RedisAddr:          *redisAddr,
		SeedRows:           *seed,
		LoadConcurrency:    *concurrency,
		LoadDuration:       *duration,
		MigrateConcurrency: *migrateN,
		Hold:               *hold,
		UsePgBouncer:       !*noBouncer,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "lab failed: %v\n", err)
		os.Exit(1)
	}
	if err := writeEvidence(*out, summary); err != nil {
		fmt.Fprintf(os.Stderr, "write evidence: %v\n", err)
		os.Exit(1)
	}
	if summary.Migration.Errors != 0 || summary.LoadAudit.Errors != 0 {
		fmt.Fprintf(os.Stderr, "lab recorded errors: migration=%d audit_load=%d\n", summary.Migration.Errors, summary.LoadAudit.Errors)
		os.Exit(1)
	}
	fmt.Printf("audit_rps=%.2f concurrency=%d migration_errors=%d explain_before_ms=%.3f explain_after_ms=%.3f\n",
		summary.LoadAudit.RPS, summary.LoadAudit.Concurrency, summary.Migration.Errors, summary.ExplainBeforeMS, summary.ExplainAfterMS)
}

func writeEvidence(dir string, summary datastore.Summary) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	files := map[string]string{
		"explain-before.txt":    summary.ExplainBefore,
		"explain-after.txt":     summary.ExplainAfter,
		"explain-partition.txt": summary.ExplainPartition,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			return err
		}
	}
	if err := writeJSON(filepath.Join(dir, "summary.json"), summary); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "load-test.json"), summary.LoadAudit); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "load-test-spend.json"), summary.LoadSpend); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "load-test-pgbouncer.json"), summary.LoadPgBouncer); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "migration.json"), summary.Migration); err != nil {
		return err
	}
	return writeJSON(filepath.Join(dir, "redis.json"), summary.Redis)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o644)
}
