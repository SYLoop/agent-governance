package testrig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestGameDayTimeline(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy/gameday/evidence/timeline.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		StartedAt              string  `json:"started_at"`
		KilledAt               string  `json:"killed_at"`
		RecoveredAt            string  `json:"recovered_at"`
		ProbesWhileDown        int     `json:"probes_while_down"`
		FailedProbes           int     `json:"failed_probes"`
		DumpSeconds            float64 `json:"dump_seconds"`
		RestoreSeconds         float64 `json:"restore_seconds"`
		TenantRowsAfterRestore int     `json:"tenant_rows_after_restore"`
		Rollback               string  `json:"rollback"`
		RollbackSeconds        float64 `json:"rollback_seconds"`
		RollbackHealthz        int     `json:"rollback_healthz"`
		PreviousBinarySHA256   string  `json:"previous_binary_sha256"`
		RunningBinarySHA256    string  `json:"running_binary_sha256"`
		DockerCompose          string  `json:"docker_compose"`
		SecondSite             string  `json:"second_site"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.StartedAt == "" || doc.KilledAt == "" || doc.RecoveredAt == "" {
		t.Fatalf("missing times %+v", doc)
	}
	if doc.FailedProbes < 1 || doc.ProbesWhileDown < doc.FailedProbes {
		t.Fatalf("probes %+v", doc)
	}
	if doc.DumpSeconds <= 0 || doc.RestoreSeconds <= 0 || doc.TenantRowsAfterRestore != 1 {
		t.Fatalf("backup %+v", doc)
	}
	if doc.Rollback != "ran" || doc.RollbackSeconds <= 0 || doc.RollbackHealthz != 200 {
		t.Fatalf("rollback %+v", doc)
	}
	if doc.PreviousBinarySHA256 == "" || doc.PreviousBinarySHA256 != doc.RunningBinarySHA256 {
		t.Fatalf("binary sha %+v", doc)
	}
	if doc.DockerCompose != "not run" || doc.SecondSite != "not run" {
		t.Fatalf("gates %+v", doc)
	}
}
