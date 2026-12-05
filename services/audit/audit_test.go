package audit

import "testing"

func TestName(t *testing.T) {
	if Name != "audit" {
		t.Fatalf("Name = %q, want audit", Name)
	}
}
