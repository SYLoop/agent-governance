package testrig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
