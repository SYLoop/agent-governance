package store

import "testing"

func TestCanonicalJSONSortsKeys(t *testing.T) {
	got, err := canonicalJSON([]byte(`{"b":1,"a":"x"}`))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"a":"x","b":1}` {
		t.Fatalf("canon = %s", got)
	}
}

func TestCanonicalJSONRejectsTrailingValue(t *testing.T) {
	if _, err := canonicalJSON([]byte(`{}{}`)); err == nil {
		t.Fatal("expected error")
	}
}
