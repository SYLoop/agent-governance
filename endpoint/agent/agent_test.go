package agent

import "testing"

func TestName(t *testing.T) {
	if Name != "endpoint-agent" {
		t.Fatalf("Name = %q, want endpoint-agent", Name)
	}
}
