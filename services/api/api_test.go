package api

import "testing"

func TestName(t *testing.T) {
	if Name != "api" {
		t.Fatalf("Name = %q, want api", Name)
	}
}
