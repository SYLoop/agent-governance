package testrig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestEphemeralRunEvidence(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), "deploy/ephemeral/evidence/run.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		DockerCompose       string  `json:"docker_compose"`
		BuildSeconds        float64 `json:"build_seconds"`
		SpinUpSeconds       float64 `json:"spin_up_seconds"`
		TeardownSeconds     float64 `json:"teardown_seconds"`
		APIHealth           int     `json:"api_health"`
		ConsoleLogin        int     `json:"console_login"`
		GatewayHealth       string  `json:"gateway_health"`
		RedisPing           string  `json:"redis_ping"`
		EphemeralTenantRows int     `json:"ephemeral_tenant_rows"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.DockerCompose != "not run" {
		t.Fatalf("docker %q", doc.DockerCompose)
	}
	if doc.BuildSeconds <= 0 || doc.SpinUpSeconds <= 0 || doc.TeardownSeconds <= 0 {
		t.Fatalf("times build=%v spin=%v tear=%v", doc.BuildSeconds, doc.SpinUpSeconds, doc.TeardownSeconds)
	}
	if doc.APIHealth != 200 || doc.ConsoleLogin != 200 || doc.GatewayHealth != "ok" || doc.RedisPing != "PONG" {
		t.Fatalf("probes %+v", doc)
	}
	if doc.EphemeralTenantRows != 1 {
		t.Fatalf("tenant rows %d", doc.EphemeralTenantRows)
	}
}
