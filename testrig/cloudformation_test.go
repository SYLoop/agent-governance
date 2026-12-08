package testrig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloudFormationTrivyGate(t *testing.T) {
	script := readRepoFile(t, "deploy/cloudformation/trivy-config.sh")
	for _, want := range []string{"0.77.0", "--severity HIGH,CRITICAL", "--exit-code 1", "control-plane.yaml"} {
		if !strings.Contains(script, want) {
			t.Fatalf("trivy-config.sh missing %q", want)
		}
	}
	tools := readRepoFile(t, "deploy/terragrunt/scripts/install-tools.sh")
	if !strings.Contains(tools, "trivy/releases/download/v0.77.0/") {
		t.Fatal("trivy pin drifted from 0.77.0")
	}
}

func TestCloudFormationTemplate(t *testing.T) {
	path := filepath.Join(repoRoot(t), "deploy/cloudformation/control-plane.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{
		"AWS::EC2::VPC",
		"AWS::ElasticLoadBalancingV2::LoadBalancer",
		"AWS::ECS::Service",
		"AWS::RDS::DBInstance",
		"AWS::ElastiCache::ReplicationGroup",
		"AWS::IAM::Role",
		"AWS::SSM::Parameter",
		"ManageMasterUserPassword: true",
		"GenerateSecretString:",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("template missing %s", want)
		}
	}
	for _, banned := range []string{"AKIA", "ASIA", "aws_secret_access_key"} {
		if strings.Contains(text, banned) {
			t.Fatalf("template contains %s", banned)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "MasterUserPassword:" || strings.HasPrefix(strings.TrimSpace(line), "MasterUserPassword:") {
			t.Fatalf("template sets MasterUserPassword: %s", line)
		}
	}
}
