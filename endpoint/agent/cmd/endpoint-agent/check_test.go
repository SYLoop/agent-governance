package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SYLoop/agent-governance/endpoint/agent/enforce"
)

func TestCheckHooks(t *testing.T) {
	bin := build(t, "governance-hook", "../hook")
	const deny = `{"policy_id":"p","version":1,"document":{"default":"allow","rules":[{"effect":"deny","command_class":"terraform-destroy"}]}}`
	const allow = `{"policy_id":"p","version":1,"document":{"default":"allow"}}`
	for _, tc := range []struct{ name, policy, want string }{
		{"blocks", deny, ""},
		{"policy allows", allow, "policy did not block"},
		{"fail-closed deny is not proof", "", "policy did not block"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			policy := filepath.Join(home, "policy.json")
			if tc.policy != "" {
				write(t, policy, tc.policy)
			}
			frags, err := enforce.InstallFragments(bin, policy, filepath.Join(home, "audit.jsonl"), filepath.Join(home, "holds"), "tenant")
			if err != nil {
				t.Fatal(err)
			}
			for _, frag := range frags {
				if frag.Family != "opencode" {
					write(t, filepath.Join(home, frag.Path), string(frag.Body))
				}
			}
			wantErr(t, checkHooks(home), tc.want)
		})
	}
	t.Run("opencode", func(t *testing.T) {
		home := t.TempDir()
		write(t, filepath.Join(home, ".config/opencode/opencode.json"), `{"plugin":["/x/opencode/plugin.mjs"]}`)
		t.Setenv("GOVERNANCE_HOOK_BIN", "")
		wantErr(t, checkHooks(home), "is not set")
		write(t, filepath.Join(home, "policy.json"), deny)
		t.Setenv("GOVERNANCE_HOOK_BIN", bin)
		t.Setenv("GOVERNANCE_POLICY", filepath.Join(home, "policy.json"))
		t.Setenv("GOVERNANCE_AUDIT", filepath.Join(home, "audit.jsonl"))
		t.Setenv("GOVERNANCE_HOLDS", filepath.Join(home, "holds"))
		t.Setenv("GOVERNANCE_TENANT", "tenant")
		wantErr(t, checkHooks(home), "")
	})
	t.Run("not registered", func(t *testing.T) {
		wantErr(t, checkHooks(t.TempDir()), "not registered")
	})
}

func TestCheckPoller(t *testing.T) {
	const id = "check-poller-test-endpoint"
	wantErr(t, checkPoller(id), "not running")
	cmd := exec.Command(build(t, "agent", "../agent"), "-control-url", "http://127.0.0.1:1", "-tenant", "t", "-endpoint", id, "-state-dir", t.TempDir())
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	wantErr(t, checkPoller(id), "")
}

func build(t *testing.T, name, pkg string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("go", "build", "-o", bin, pkg).CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", pkg, err, out)
	}
	return bin
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, err error, want string) {
	t.Helper()
	if want == "" && err != nil {
		t.Fatal(err)
	}
	if want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
		t.Fatalf("err = %v, want %q", err, want)
	}
}
