package testrig

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSkippedModelCheckIsNotAPass(t *testing.T) {
	skipped := []HarnessResult{{
		Harness:     "claude-code",
		Credentials: "absent",
		Checks: []Check{
			passCheck(CheckDetect, "bin"),
			skipCheck(CheckLiveEnforce, "no key"),
			skipCheck(CheckLiveMCP, "no key"),
			skipCheck(CheckLiveKill, "no key"),
		},
	}}
	if n := PassCount(skipped); n != 1 {
		t.Fatalf("pass count %d; a skipped model check was counted", n)
	}
	if n := modelPassCount(skipped); n != 0 {
		t.Fatalf("model pass count %d", n)
	}
	if reasons := ModelSkipCountedAsPass(skipped); len(reasons) != 0 {
		t.Fatalf("clean skip: %v", reasons)
	}
	if reasons := CredentialFreeModelChecks(skipped); len(reasons) != 0 {
		t.Fatalf("credential-free skip: %v", reasons)
	}

	marked := []HarnessResult{{
		Harness:     "claude-code",
		Credentials: "absent",
		Checks: []Check{
			{Name: CheckLiveEnforce, Status: StatusPass, Detail: "skipped"},
			skipCheck(CheckLiveMCP, "no key"),
			skipCheck(CheckLiveKill, "no key"),
		},
	}}
	if reasons := ModelSkipCountedAsPass(marked); len(reasons) == 0 {
		t.Fatal("a live check marked pass with no credentials was accepted")
	}
	if reasons := CredentialFreeModelChecks(marked); len(reasons) == 0 {
		t.Fatal("credential-free gate accepted a model pass")
	}
	if PassCount(marked) != 1 || modelPassCount(marked) != 1 {
		t.Fatalf("pass counts pass=%d model=%d", PassCount(marked), modelPassCount(marked))
	}

	present := []HarnessResult{{
		Harness:     "codex",
		Credentials: "present",
		Checks: []Check{
			passCheck(CheckLiveEnforce, "denied"),
			failCheck(CheckLiveMCP, "launch not observed"),
			passCheck(CheckLiveKill, "stopped"),
		},
	}}
	if reasons := ModelSkipCountedAsPass(present); len(reasons) != 0 {
		t.Fatalf("a real model pass was treated as a skipped pass: %v", reasons)
	}
}

func TestCredentialFreeModelChecksRejectsMissingResults(t *testing.T) {
	if reasons := CredentialFreeModelChecks(nil); len(reasons) == 0 {
		t.Fatal("empty results were accepted")
	}
	dir := t.TempDir()
	body := []byte(`{"harness":"opencode","credentials":"absent","checks":[` +
		`{"name":"live_enforce","status":"SKIPPED-NO-CREDENTIALS","detail":"no key"},` +
		`{"name":"live_mcp","status":"SKIPPED-NO-CREDENTIALS","detail":"no key"},` +
		`{"name":"live_kill","status":"SKIPPED-NO-CREDENTIALS","detail":"no key"}]}` + "\n")
	if err := os.WriteFile(filepath.Join(dir, "opencode.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.json"), []byte(`{"other":true}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := LoadResults(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || loaded[0].Harness != "opencode" {
		t.Fatalf("loaded %#v", loaded)
	}
	if reasons := CredentialFreeModelChecks(loaded); len(reasons) != 0 {
		t.Fatal(reasons)
	}
}
