package datastore

import (
	"strings"
	"testing"
	"time"
)

func TestSchemaV1IsPreExpand(t *testing.T) {
	sql := SchemaV1()
	start := strings.Index(sql, "CREATE TABLE endpoint_events")
	if start < 0 {
		t.Fatal("endpoint_events missing")
	}
	rest := sql[start:]
	end := strings.Index(rest, ";")
	table := rest[:end]
	if strings.Contains(table, "payload_json") {
		t.Fatal("v1 endpoint_events already has the expand column")
	}
	if !strings.Contains(table, "payload TEXT") {
		t.Fatal("v1 endpoint_events payload column missing")
	}
	if strings.Contains(sql, "CREATE INDEX") {
		t.Fatal("v1 schema creates a secondary index")
	}
	if !strings.Contains(sql, "PARTITION BY RANGE") {
		t.Fatal("v1 schema is not partitioned")
	}
}

func TestPartitionDDL(t *testing.T) {
	ddl := PartitionDDL(time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC))
	for _, name := range []string{"spend_events_part_2026_10", "spend_events_part_2026_12", "spend_events_part_2027_01", "audit_ingest_2026_11"} {
		if !strings.Contains(ddl, name) {
			t.Fatalf("missing %s\n%s", name, ddl)
		}
	}
	early := PartitionDDL(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC))
	if !strings.Contains(early, "spend_events_part_2026_01") {
		t.Fatalf("march 1 seed window missed january:\n%s", early)
	}
}

func TestSpendIndexIsConcurrent(t *testing.T) {
	if !strings.Contains(SpendIndexDDL, "CONCURRENTLY") {
		t.Fatal(SpendIndexDDL)
	}
	if !strings.Contains(SpendIndexDDL, "tenant_id, model, occurred_at") {
		t.Fatal(SpendIndexDDL)
	}
}
