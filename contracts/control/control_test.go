package control

import "testing"

func TestParseScope(t *testing.T) {
	got, err := ParseScope(" endpoint ")
	if err != nil || got != ScopeEndpoint {
		t.Fatalf("got %q %v", got, err)
	}
	got, err = ParseScope("team")
	if err != nil || got != ScopeTeam {
		t.Fatalf("team %q %v", got, err)
	}
	if _, err := ParseScope("user"); err == nil {
		t.Fatal("expected invalid scope")
	}
}

func TestValidKind(t *testing.T) {
	if !ValidKind(EventToolCall) || ValidKind("prompt") {
		t.Fatal("kind set")
	}
}
