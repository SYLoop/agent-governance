package release

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sample() Record {
	return Record{
		Version:    "6a.0",
		From:       "ef88755afb742b6a341af8ee9ce7506d0cd9781d",
		To:         "0123456789abcdef0123456789abcdef01234567",
		RecordedAt: "2026-12-08T01:30:00Z",
		Gates: []Gate{
			{Name: "format", Result: ResultSuccess},
			{Name: "e2e", Result: ResultNotRun, Detail: "not run for this record"},
		},
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(sample()); err != nil {
		t.Fatal(err)
	}
	bad := sample()
	bad.Gates[1].Detail = ""
	if err := Validate(bad); err == nil {
		t.Fatal("not-run without a reason was accepted")
	}
	bad = sample()
	bad.From = bad.To
	if err := Validate(bad); err == nil {
		t.Fatal("empty range was accepted")
	}
	bad = sample()
	bad.Gates[0].Result = "skipped"
	if err := Validate(bad); err == nil {
		t.Fatal("skipped was accepted as a result")
	}
}

func TestAppendAndChangelog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "ledger.json")
	rec := sample()
	if err := Append(path, rec); err != nil {
		t.Fatal(err)
	}
	if err := Append(path, rec); err == nil {
		t.Fatal("duplicate version was accepted")
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	text := Changelog(loaded)
	if !strings.Contains(text, "## 6a.0") || !strings.Contains(text, "Do not edit by hand") {
		t.Fatalf("changelog:\n%s", text)
	}
	if !strings.Contains(text, "e2e: not-run (not run for this record)") {
		t.Fatalf("changelog:\n%s", text)
	}
	if strings.Contains(text, "skipped") {
		t.Fatal("changelog invented a skip")
	}
	_ = os.Remove(path)
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
}
