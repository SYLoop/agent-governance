package testrig

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestComposeDeclaresControlPlane(t *testing.T) {
	root := loadWorkflow(t, "deploy/compose.yaml")
	services := mapValue(t, root, "services")
	got := mapKeys(t, services)
	slices.Sort(got)
	want := []string{
		"api", "audit", "console", "gateway", "grafana", "loki", "nats",
		"otel-collector", "policy", "postgres", "prometheus", "redis", "tempo",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("compose services = %v, want %v", got, want)
	}
	for _, name := range []string{"api", "gateway", "console", "postgres", "redis"} {
		svc := mapValue(t, services, name)
		if mapValue(t, svc, "healthcheck") == nil {
			t.Errorf("%s has no healthcheck", name)
		}
	}
	policy := mapValue(t, services, "policy")
	profiles := seqValues(t, mapValue(t, policy, "profiles"))
	if !slices.Equal(profiles, []string{"split-workers"}) {
		t.Fatalf("policy profiles = %v", profiles)
	}
}

func TestGrafanaNeedsLogin(t *testing.T) {
	grafana := mapValue(t, mapValue(t, loadWorkflow(t, "deploy/compose.yaml"), "services"), "grafana")
	ports := seqValues(t, mapValue(t, grafana, "ports"))
	if !slices.Equal(ports, []string{"127.0.0.1:${GRAFANA_PORT:-3000}:3000"}) {
		t.Fatalf("grafana ports = %v", ports)
	}
	for _, rel := range []string{"deploy/compose.yaml", "deploy/helm/agent-governance/templates/otel.yaml"} {
		raw, err := os.ReadFile(filepath.Join(repoRoot(t), rel))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "GF_AUTH_ANONYMOUS") || !strings.Contains(string(raw), "GF_SECURITY_ADMIN_PASSWORD") {
			t.Errorf("%s: grafana must require the admin password", rel)
		}
	}
}

func TestHelmChartExists(t *testing.T) {
	root := repoRoot(t)
	for _, rel := range []string{
		"deploy/helm/agent-governance/Chart.yaml",
		"deploy/helm/agent-governance/values.yaml",
		"deploy/helm/agent-governance/templates/control-plane.yaml",
		"deploy/helm/agent-governance/templates/postgres.yaml",
		"deploy/install.sh",
		"deploy/uninstall.sh",
		"deploy/install-endpoint.sh",
		"deploy/uninstall-endpoint.sh",
		"docs/quick-start.md",
	} {
		info, err := os.Stat(filepath.Join(root, rel))
		if err != nil {
			t.Errorf("missing %s: %v", rel, err)
			continue
		}
		if info.IsDir() || info.Size() == 0 {
			t.Errorf("%s is empty", rel)
		}
	}
	chart := loadWorkflow(t, "deploy/helm/agent-governance/Chart.yaml")
	if scalar(t, mapValue(t, chart, "name")) != "agent-governance" {
		t.Fatalf("chart name = %s", scalar(t, mapValue(t, chart, "name")))
	}
}
