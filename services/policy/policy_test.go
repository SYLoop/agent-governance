package policy

import "testing"

func TestName(t *testing.T) {
	if Name != "policy" {
		t.Fatalf("Name = %q, want policy", Name)
	}
}
