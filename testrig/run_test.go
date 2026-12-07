package testrig

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/endpoint/agent/runtime"
)

func TestCredentialFreeStubDoesNotPassLiveChecks(t *testing.T) {
	root := repoRoot(t)
	hook := buildHook(t, root)
	bins := stubBinaries(t, "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo \"stub 1.0.0\"; exit 0; fi\nexec sleep 30\n")
	agentURL := startRigAgent(t)
	control := fakeControl(t)
	deps := Deps{
		Level: "credential-free", RepoRoot: root, RigHome: t.TempDir(),
		HookBin: hook, Plugin: filepath.Join(root, "endpoint", "agent", "enforce", "opencode", "plugin.mjs"),
		AgentURL: agentURL, Control: control, SearchDirs: []string{bins}, Tenant: "tenant-test",
	}
	results := Run(context.Background(), deps)
	if len(results) != 5 {
		t.Fatalf("results %d", len(results))
	}
	raw, err := json.Marshal(results)
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range results {
		if result.Credentials != "absent" {
			t.Fatalf("%s credentials %s", result.Harness, result.Credentials)
		}
		for _, check := range result.Checks {
			switch check.Name {
			case CheckDetect, CheckInventory, CheckEnforce, CheckMCP, CheckKill:
				if check.Status != StatusPass {
					t.Fatalf("%s %s = %s (%s)", result.Harness, check.Name, check.Status, check.Detail)
				}
			case CheckLiveEnforce, CheckLiveMCP, CheckLiveKill:
				if check.Status != StatusSkippedNoCredentials {
					t.Fatalf("%s %s = %s", result.Harness, check.Name, check.Status)
				}
				if strings.Contains(check.Status, "pass") {
					t.Fatal("skip status contains pass")
				}
			default:
				t.Fatalf("unexpected check %s", check.Name)
			}
		}
		if !strings.Contains(result.Version, "stub 1.0.0") {
			t.Fatalf("version %q", result.Version)
		}
	}
	summary := Summary("credential-free", "endpoint ep-1", results)
	if !strings.Contains(summary, StatusSkippedNoCredentials) || !strings.Contains(summary, "| `claude-code` |") {
		t.Fatalf("summary:\n%s", summary)
	}
	if strings.Contains(string(raw), "gemini") {
		t.Fatal("gemini appeared in results")
	}
}

func TestLiveFailureDoesNotPassAndScrubsSecret(t *testing.T) {
	root := repoRoot(t)
	hook := buildHook(t, root)
	secret := "unit-test-credential-value"
	script := "#!/bin/sh\nif [ \"$1\" = \"--version\" ]; then echo \"stub 2\"; exit 0; fi\necho \"$ANTHROPIC_API_KEY\"\nexit 1\n"
	bins := stubBinaries(t, script)
	deps := Deps{
		Level: "live", RepoRoot: root, RigHome: t.TempDir(),
		HookBin: hook, Plugin: filepath.Join(root, "endpoint", "agent", "enforce", "opencode", "plugin.mjs"),
		AgentURL: startRigAgent(t), Control: fakeControl(t), SearchDirs: []string{bins},
		Creds:  map[string]map[string]string{"claude-code": {"ANTHROPIC_API_KEY": secret}},
		Tenant: "tenant-test",
	}
	var claude HarnessResult
	for _, result := range Run(context.Background(), deps) {
		if result.Harness == "claude-code" {
			claude = result
		}
	}
	raw, err := json.Marshal(claude)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), secret) {
		t.Fatalf("secret leaked into result: %s", raw)
	}
	for _, check := range claude.Checks {
		if check.Name == CheckLiveEnforce && check.Status != StatusFail {
			t.Fatalf("live enforce with a stub that does not hit the hook: %s %s", check.Status, check.Detail)
		}
		if check.Status == StatusPass && strings.Contains(check.Detail, secret) {
			t.Fatal("passed check contains the secret")
		}
	}
}

func TestCredentialsFileModeAndEnvOverride(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "credentials.json")
	body := []byte(`{"codex":{"CODEX_API_KEY":"file-credential-value","OPENAI_API_KEY":"ignored-not-a-codex-exec-key"}}`)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCredentials(path, nil); err == nil {
		t.Fatal("mode 0644 was accepted")
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := LoadCredentials(path, []string{"CODEX_API_KEY=env-credential-value", "ANTHROPIC_API_KEY=claude-credential-value"})
	if err != nil {
		t.Fatal(err)
	}
	if got["codex"]["CODEX_API_KEY"] != "env-credential-value" {
		t.Fatalf("env did not override file: %#v", got["codex"])
	}
	if _, ok := got["codex"]["OPENAI_API_KEY"]; ok {
		t.Fatal("OPENAI_API_KEY is not a Codex exec credential")
	}
	if got["claude-code"]["ANTHROPIC_API_KEY"] != "claude-credential-value" {
		t.Fatalf("claude %#v", got["claude-code"])
	}
	names := CredentialNames(got, "codex")
	if len(names) != 1 || names[0] != "CODEX_API_KEY" {
		t.Fatalf("names %v", names)
	}
}

func TestReapedHarnessUsesStandIn(t *testing.T) {
	agentURL := startRigAgent(t)
	dead := exec.Command("sleep", "30")
	if err := dead.Start(); err != nil {
		t.Fatal(err)
	}
	_ = dead.Process.Kill()
	_ = dead.Wait()
	_, gone := signalStop(agentURL, "claude-code", "harness", dead)
	if !gone {
		t.Fatal("reaped pid was registered")
	}
	replaced := stopStandIn(agentURL, "claude-code", "harness exited before it could be registered")
	if replaced.Status != StatusPass || !strings.Contains(replaced.Detail, "stand-in") {
		t.Fatalf("stand-in = %s %s", replaced.Status, replaced.Detail)
	}
}

func TestMergeEnvReplacesExisting(t *testing.T) {
	got := MergeEnv([]string{"HOME=/real", "PATH=/usr/bin", "HOME=/also"}, "HOME=/rig")
	if strings.Join(got, "\n") != "PATH=/usr/bin\nHOME=/rig" {
		t.Fatalf("env = %#v", got)
	}
}

func TestLiveArgvShapes(t *testing.T) {
	for _, spec := range Specs() {
		argv := spec.LiveArgv("Run the blocked command")
		if len(argv) == 0 {
			t.Fatalf("%s has no live argv", spec.ID)
		}
		joined := strings.Join(argv, " ")
		switch spec.ID {
		case "claude-code":
			if strings.Contains(joined, "--bare") || !strings.Contains(joined, "-p") {
				t.Fatalf("claude argv %v", argv)
			}
		case "codex":
			if !strings.Contains(joined, "exec") {
				t.Fatalf("codex argv %v", argv)
			}
		case "grok":
			if !strings.HasPrefix(argv[0], "--single=") {
				t.Fatalf("grok argv %v", argv)
			}
		case "agy":
			if !strings.HasPrefix(argv[0], "--print=") {
				t.Fatalf("agy argv %v", argv)
			}
		}
	}
	if _, ok := harnessLookup("gemini-cli"); ok {
		t.Fatal("gemini-cli is a harness")
	}
}

func harnessLookup(name string) (struct{}, bool) {
	for _, spec := range Specs() {
		if spec.ID == name {
			return struct{}{}, true
		}
	}
	return struct{}{}, false
}

func buildHook(t *testing.T, root string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "governance-hook")
	cmd := exec.Command("go", "build", "-o", bin, "./cmd/hook")
	cmd.Dir = filepath.Join(root, "endpoint", "agent")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build hook: %v\n%s", err, out)
	}
	return bin
}

func stubBinaries(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	for _, spec := range Specs() {
		path := filepath.Join(dir, spec.Binaries[0])
		if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func fakeControl(t *testing.T) Control {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/decisions/mcp") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"configured": true,
				"decisions": []map[string]string{{
					"effect": "blocked", "reason": "unknown", "command_or_url": unlistedCommand,
				}},
			})
			return
		}
		if strings.Contains(r.URL.Path, "/audit") {
			_ = json.NewEncoder(w).Encode([]map[string]any{{
				"action":  "policy.decide.mcp",
				"payload": []byte(`{"decisions":[{"effect":"blocked","command_or_url":"unlisted-mcp-server"}]}`),
			}})
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return Control{Base: srv.URL, Tenant: "tenant-test", PolicyID: "pol-1", Actor: "live-rig"}
}

func startRigAgent(t *testing.T) string {
	t.Helper()
	var n atomic.Int64
	cp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/sessions") {
			var body struct {
				Family string `json:"family"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(control.Session{
				ID: "sess-" + body.Family + "-" + strconv.FormatInt(n.Add(1), 10), Family: body.Family,
				State: control.StateRunning, StartedAt: time.Now().UTC(),
			})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"blocks":[],"commands":[]}`))
	}))
	t.Cleanup(cp.Close)
	agent, err := runtime.Start(t.Context(), runtime.Config{
		ControlURL: cp.URL, TenantID: "tenant-test", EndpointID: "ep-1",
		StateDir: t.TempDir(), ListenAddr: "127.0.0.1:0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = agent.Close() })
	return agent.Addr()
}
