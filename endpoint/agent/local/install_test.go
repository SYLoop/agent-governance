package local

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testEnv(t *testing.T) (Home, Env) {
	t.Helper()
	root := t.TempDir()
	return Home{Root: filepath.Join(root, "agov")}, Env{Home: filepath.Join(root, "home")}
}

const userSettings = `{
  "model": "opus",
  "hooks": {
    "PreToolUse": [
      {"matcher": "Bash", "hooks": [{"type": "command", "command": "my-own-linter"}]}
    ]
  }
}`

func TestInstallIsIdempotentAndKeepsUserHooks(t *testing.T) {
	h, env := testEnv(t)
	settings := filepath.Join(env.Home, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(userSettings), 0o600); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1, 0)
	ch, err := Install(h, env, "/opt/agov/bin/agov", []string{"claude-code", "opencode"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if ch[0].Action != "installed" || ch[1].Action != "installed" {
		t.Fatalf("first install: %+v", ch)
	}
	first, _ := os.ReadFile(settings)
	ch, err = Install(h, env, "/opt/agov/bin/agov", []string{"claude-code", "opencode"}, now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if ch[0].Action != "unchanged" || ch[1].Action != "unchanged" {
		t.Fatalf("second install should change nothing: %+v", ch)
	}
	second, _ := os.ReadFile(settings)
	if string(first) != string(second) {
		t.Fatal("second install rewrote settings.json")
	}
	var doc map[string]any
	if err := json.Unmarshal(second, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["model"] != "opus" {
		t.Fatal("unrelated settings lost")
	}
	pre := doc["hooks"].(map[string]any)["PreToolUse"].([]any)
	if len(pre) != 2 || !strings.Contains(string(second), "my-own-linter") {
		t.Fatalf("user hook lost or agov hook duplicated: %s", second)
	}
	agovMatcher := pre[1].(map[string]any)
	if agovMatcher["onFailure"] != "block" || agovMatcher["matcher"] != "*" {
		t.Fatalf("agov matcher = %v", agovMatcher)
	}
	for _, ev := range []string{"PostToolUse", "SessionStart"} {
		if _, ok := doc["hooks"].(map[string]any)[ev]; !ok {
			t.Fatalf("%s not registered", ev)
		}
	}
	if _, err := os.Stat(settings + ".agov-backup"); err != nil {
		t.Fatal("no backup of the user's settings")
	}
	plugin, err := os.ReadFile(h.Plugin())
	if err != nil || !strings.Contains(string(plugin), "tool.execute.before") || !strings.Contains(string(plugin), "/opt/agov/bin/agov") {
		t.Fatalf("opencode plugin: %v %s", err, plugin)
	}
	oc, _ := os.ReadFile(filepath.Join(env.Home, ".config", "opencode", "opencode.json"))
	if !strings.Contains(string(oc), "file://"+h.Plugin()) {
		t.Fatalf("opencode.json does not list the plugin: %s", oc)
	}
	if _, err := os.Stat(h.Policy()); err != nil {
		t.Fatal("default policy not written")
	}
}

func TestUninstallRemovesOnlyAgov(t *testing.T) {
	h, env := testEnv(t)
	settings := filepath.Join(env.Home, ".claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(settings), 0o700)
	_ = os.WriteFile(settings, []byte(userSettings), 0o600)
	if _, err := Install(h, env, "/opt/agov", []string{"claude-code", "opencode"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	ch, err := Uninstall(h, env, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch) != 2 || ch[0].Action != "removed" || ch[1].Action != "removed" {
		t.Fatalf("uninstall: %+v", ch)
	}
	raw, _ := os.ReadFile(settings)
	if strings.Contains(string(raw), Marker) || !strings.Contains(string(raw), "my-own-linter") {
		t.Fatalf("after uninstall: %s", raw)
	}
	var doc map[string]any
	_ = json.Unmarshal(raw, &doc)
	if _, ok := doc["hooks"].(map[string]any)["PostToolUse"]; ok {
		t.Fatal("empty agov-only event left behind")
	}
	if _, err := os.Stat(h.Plugin()); !os.IsNotExist(err) {
		t.Fatal("opencode plugin not removed")
	}
	oc, _ := os.ReadFile(filepath.Join(env.Home, ".config", "opencode", "opencode.json"))
	if strings.Contains(string(oc), "opencode-plugin.js") {
		t.Fatalf("plugin entry left in opencode.json: %s", oc)
	}
	ch, err = Uninstall(h, env, []string{"claude-code"})
	if err != nil || ch[0].Action != "absent" {
		t.Fatalf("second uninstall: %+v %v", ch, err)
	}
	if _, err := os.Stat(h.Policy()); err != nil {
		t.Fatal("uninstall must keep the policy")
	}
}

func TestInstallRespectsConfigEnv(t *testing.T) {
	h, env := testEnv(t)
	env.ClaudeConfigDir = filepath.Join(env.Home, "alt-claude")
	env.XDGConfigHome = filepath.Join(env.Home, "xdg")
	if _, err := Install(h, env, "/opt/agov", []string{"claude-code", "opencode"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(env.ClaudeConfigDir, "settings.json"), filepath.Join(env.XDGConfigHome, "opencode", "opencode.json")} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

func TestInstallRefusesRelativeBinaryAndBadJSON(t *testing.T) {
	h, env := testEnv(t)
	if _, err := Install(h, env, "agov", []string{"claude-code"}, time.Now()); err == nil {
		t.Fatal("relative binary accepted")
	}
	settings := filepath.Join(env.Home, ".claude", "settings.json")
	_ = os.MkdirAll(filepath.Dir(settings), 0o700)
	_ = os.WriteFile(settings, []byte("{not json"), 0o600)
	if _, err := Install(h, env, "/opt/agov", []string{"claude-code"}, time.Now()); err == nil {
		t.Fatal("broken settings.json was overwritten")
	}
	raw, _ := os.ReadFile(settings)
	if string(raw) != "{not json" {
		t.Fatal("broken settings.json was modified")
	}
}

func TestHookCommandQuotesPaths(t *testing.T) {
	cmd := HookCommand("/opt/my agov/agov", Home{Root: "/home/a b/.agov"}, "claude-code")
	want := `AGOV_MANAGED=1 AGOV_HOME='/home/a b/.agov' '/opt/my agov/agov' hook --harness claude-code`
	if cmd != want {
		t.Fatalf("got  %s\nwant %s", cmd, want)
	}
}

func TestOpenCodeInstallKeepsOtherPluginsAndSettings(t *testing.T) {
	h, env := testEnv(t)
	cfg := filepath.Join(env.Home, ".config", "opencode", "opencode.json")
	_ = os.MkdirAll(filepath.Dir(cfg), 0o700)
	_ = os.WriteFile(cfg, []byte(`{"model":"anthropic/x","plugin":["opencode-wakatime"]}`), 0o600)
	for i := 0; i < 2; i++ {
		if _, err := Install(h, env, "/opt/agov", []string{"opencode"}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	var doc map[string]any
	raw, _ := os.ReadFile(cfg)
	_ = json.Unmarshal(raw, &doc)
	list := doc["plugin"].([]any)
	if len(list) != 2 || list[0] != "opencode-wakatime" || doc["model"] != "anthropic/x" {
		t.Fatalf("opencode.json after two installs: %s", raw)
	}
	if _, err := Uninstall(h, env, nil); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(cfg)
	if !strings.Contains(string(raw), "opencode-wakatime") || strings.Contains(string(raw), "agov") {
		t.Fatalf("after uninstall: %s", raw)
	}
	// OpenCode writes a comment-free opencode.jsonc itself: agov edits it.
	jsonc := filepath.Join(filepath.Dir(cfg), "opencode.jsonc")
	_ = os.WriteFile(jsonc, []byte(`{"$schema": "https://opencode.ai/config.json"}`), 0o600)
	if _, err := Install(h, env, "/opt/agov", []string{"opencode"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(jsonc); !strings.Contains(string(raw), "opencode-plugin.js") {
		t.Fatalf("jsonc not edited: %s", raw)
	}
	// A JSONC file with comments is refused with a hint, not rewritten.
	_ = os.WriteFile(jsonc, []byte("{\n  // mine\n}"), 0o600)
	if _, err := Install(h, env, "/opt/agov", []string{"opencode"}, time.Now()); err == nil || !strings.Contains(err.Error(), "has comments") {
		t.Fatalf("commented jsonc must be refused with a hint, got %v", err)
	}
}
