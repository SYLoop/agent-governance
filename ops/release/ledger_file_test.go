package release

import (
	"os"
	"testing"
)

func TestCommittedLedgerMatchesChangelog(t *testing.T) {
	records, err := Load("ledger.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || records[0].Version != "6a.0" {
		t.Fatalf("records = %+v", records)
	}
	if err := Validate(records[0]); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("CHANGELOG.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != Changelog(records) {
		t.Fatalf("changelog drifted from the ledger\n%s", got)
	}
}
