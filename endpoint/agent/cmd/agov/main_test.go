package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// These tests run the built agov binary the way a harness does: the hook
// command from settings.json through /bin/sh, payload on stdin.

var agovBin string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "agov-bin")
	if err != nil {
		panic(err)
	}
	agovBin = filepath.Join(dir, "agov")
	if out, err := exec.Command("go", "build", "-o", agovBin, ".").CombinedOutput(); err != nil {
		panic(string(out))
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type sandbox struct {
	t    *testing.T
	home string
	env  []string
}

func newSandbox(t *testing.T) *sandbox {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	return &sandbox{t: t, home: home, env: []string{"HOME=" + home, "PATH=/usr/bin:/bin", "AGOV_HOLD_TIMEOUT=10s"}}
}

func (s *sandbox) agov(stdin string, args ...string) (string, int) {
	s.t.Helper()
	cmd := exec.Command(agovBin, args...)
	cmd.Env = s.env
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		s.t.Fatal(err)
	}
	return string(out), code
}

// hookCommand returns the PreToolUse command agov wrote into settings.json.
func (s *sandbox) hookCommand() string {
	raw, err := os.ReadFile(filepath.Join(s.home, ".claude", "settings.json"))
	if err != nil {
		s.t.Fatal(err)
	}
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		s.t.Fatal(err)
	}
	return doc.Hooks["PreToolUse"][0].Hooks[0].Command
}

func (s *sandbox) harnessCall(payload string) (decision, reason string) {
	s.t.Helper()
	cmd := exec.Command("/bin/sh", "-c", s.hookCommand())
	cmd.Env = s.env
	cmd.Stdin = strings.NewReader(payload)
	out, err := cmd.Output()
	if err != nil {
		s.t.Fatalf("hook: %v %s", err, out)
	}
	var m struct {
		H struct {
			D string `json:"permissionDecision"`
			R string `json:"permissionDecisionReason"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out, &m); err != nil {
		s.t.Fatalf("hook output %q: %v", out, err)
	}
	return m.H.D, m.H.R
}

func payload(session, id, command string) string {
	b, _ := json.Marshal(map[string]any{"session_id": session, "hook_event_name": "PreToolUse", "cwd": "/work/p", "tool_name": "Bash", "tool_use_id": id, "tool_input": map[string]any{"command": command}})
	return string(b)
}

func TestCLIInstallHookLogVerifyUninstall(t *testing.T) {
	s := newSandbox(t)
	out, code := s.agov("", "install", "--harness", "claude-code,opencode")
	if code != 0 || !strings.Contains(out, "claude-code  installed") {
		t.Fatalf("install: %d %s", code, out)
	}
	if out, _ := s.agov("", "install", "--harness", "claude-code,opencode"); !strings.Contains(out, "unchanged") {
		t.Fatalf("second install: %s", out)
	}
	if d, r := s.harnessCall(payload("s", "t1", "terraform destroy")); d != "deny" || !strings.Contains(r, "terraform-destroy") {
		t.Fatalf("terraform destroy: %s %s", d, r)
	}
	if d, _ := s.harnessCall(payload("s", "t2", "go test ./...")); d != "allow" {
		t.Fatal("go test should be allowed")
	}
	out, code = s.agov("", "log", "-n", "0")
	if code != 0 || !strings.Contains(out, "terraform-destroy") || !strings.Contains(out, "agov.install") {
		t.Fatalf("log: %s", out)
	}
	out, code = s.agov("", "verify")
	if code != 0 || !strings.Contains(out, `"ok": true`) {
		t.Fatalf("verify: %d %s", code, out)
	}
	out, code = s.agov("", "export", "--format", "csv")
	if code != 0 || !strings.HasPrefix(out, "seq,id,at,actor") {
		t.Fatalf("export: %s", out)
	}
	out, code = s.agov("", "status")
	if code != 0 || !strings.Contains(out, "claude-code  installed") {
		t.Fatalf("status: %s", out)
	}
	out, code = s.agov("", "uninstall")
	if code != 0 || !strings.Contains(out, "removed") {
		t.Fatalf("uninstall: %s", out)
	}
}

func TestCLIHoldApprove(t *testing.T) {
	s := newSandbox(t)
	if _, code := s.agov("", "install", "--harness", "claude-code"); code != 0 {
		t.Fatal("install failed")
	}
	type result struct{ d, r string }
	done := make(chan result, 1)
	go func() {
		d, r := s.harnessCall(payload("s", "push-1", "git push -f origin main"))
		done <- result{d, r}
	}()
	var id string
	for i := 0; i < 100 && id == ""; i++ {
		time.Sleep(50 * time.Millisecond)
		out, _ := s.agov("", "holds")
		for _, line := range strings.Split(out, "\n")[1:] {
			if f := strings.Fields(line); len(f) > 0 && len(f[0]) == 32 {
				id = f[0]
			}
		}
	}
	if id == "" {
		t.Fatal("hold never appeared in agov holds")
	}
	out, code := s.agov("", "approve", id, "--note", "hotfix")
	if code != 0 || !strings.Contains(out, "user:") {
		t.Fatalf("approve: %s", out)
	}
	r := <-done
	if r.d != "allow" {
		t.Fatalf("held call after approval: %+v", r)
	}
	out, _ = s.agov("", "log", "-target", id)
	for _, want := range []string{"enforcement.hold", "approval.decide", "enforcement.decision"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log for hold missing %s:\n%s", want, out)
		}
	}
}

func TestCLIHookPanicsAreBlocking(t *testing.T) {
	s := newSandbox(t)
	_, code := s.agov("", "hook")
	if code != 2 {
		t.Fatalf("hook without --harness exit %d, want 2 (Claude Code treats 2 as blocking)", code)
	}
}
