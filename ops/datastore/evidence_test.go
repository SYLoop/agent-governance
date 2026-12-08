package datastore

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestCommittedEvidence(t *testing.T) {
	summaryRaw, err := os.ReadFile("evidence/summary.json")
	if err != nil {
		t.Fatal(err)
	}
	var summary Summary
	if err := json.Unmarshal(summaryRaw, &summary); err != nil {
		t.Fatal(err)
	}
	if summary.LoadAudit.RPS <= 0 || summary.LoadAudit.Concurrency <= 0 || summary.LoadAudit.Requests <= 0 {
		t.Fatalf("audit load = %+v", summary.LoadAudit)
	}
	if summary.LoadAudit.Errors != 0 {
		t.Fatalf("audit load errors = %d", summary.LoadAudit.Errors)
	}
	if summary.LoadSpend.RPS <= 0 || summary.LoadSpend.Concurrency != summary.LoadAudit.Concurrency {
		t.Fatalf("spend load = %+v", summary.LoadSpend)
	}
	if summary.Migration.Errors != 0 {
		t.Fatalf("migration errors = %d", summary.Migration.Errors)
	}
	seen := map[string]bool{}
	for _, phase := range summary.Migration.Phases {
		seen[phase.Name] = true
		if phase.Requests == 0 || phase.Errors != 0 {
			t.Fatalf("phase %+v", phase)
		}
	}
	for _, name := range []string{"expand", "backfill", "contract"} {
		if !seen[name] {
			t.Fatalf("missing phase %s", name)
		}
	}
	if summary.ExplainMatchedRows <= 0 {
		t.Fatal("explain predicate matched no rows")
	}
	if summary.ExplainBeforeMS <= 0 || summary.ExplainAfterMS <= 0 {
		t.Fatalf("explain times before=%v after=%v", summary.ExplainBeforeMS, summary.ExplainAfterMS)
	}
	before, err := os.ReadFile("evidence/explain-before.txt")
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile("evidence/explain-after.txt")
	if err != nil {
		t.Fatal(err)
	}
	part, err := os.ReadFile("evidence/explain-partition.txt")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"before": string(before), "after": string(after), "partition": string(part)} {
		if !strings.Contains(body, "Execution Time:") {
			t.Fatalf("%s explain has no Execution Time", name)
		}
	}
	if !strings.Contains(string(before), "Seq Scan") {
		t.Fatal("before plan did not sequence scan")
	}
	if !strings.Contains(string(after), "Index") {
		t.Fatal("after plan did not use an index")
	}
	if !summary.RedisRan || summary.Redis.RPS <= 0 {
		t.Fatalf("redis = ran:%v %+v note:%s", summary.RedisRan, summary.Redis, summary.RedisNote)
	}
	if !summary.PgBouncerRan || summary.LoadPgBouncer.RPS <= 0 || summary.LoadPgBouncer.Errors != 0 {
		t.Fatalf("pgbouncer ran:%v %+v note:%s", summary.PgBouncerRan, summary.LoadPgBouncer, summary.PgBouncerNote)
	}
}
