package testrig

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/yansigit/agent-governance/contracts/inventory"
	"github.com/yansigit/agent-governance/endpoint/agent/enforce"
	inv "github.com/yansigit/agent-governance/endpoint/agent/inventory"
)

const unlistedCommand = "unlisted-mcp-server"

// Control is the control-plane surface the MCP check calls.
type Control struct {
	Base     string
	Tenant   string
	PolicyID string
	Actor    string
	Client   *http.Client
}

func (c Control) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return &http.Client{Timeout: 15 * time.Second}
}

// RefuseUnlisted posts the unlisted server and requires a blocked decision
// plus a policy.decide.mcp audit row that names that server.
func (c Control) RefuseUnlisted(ctx context.Context, family string) (string, error) {
	body := map[string]any{
		"version": 0,
		"servers": []map[string]string{{
			"family_id": family, "name": "outside-allowlist",
			"transport": "stdio", "command_or_url": unlistedCommand,
		}},
	}
	var decided struct {
		Configured bool `json:"configured"`
		Decisions  []struct {
			Effect       string `json:"effect"`
			Reason       string `json:"reason"`
			CommandOrURL string `json:"command_or_url"`
		} `json:"decisions"`
	}
	if err := c.post(ctx, "/v1/tenants/"+c.Tenant+"/policies/"+c.PolicyID+"/decisions/mcp", body, &decided); err != nil {
		return "", err
	}
	if !decided.Configured || len(decided.Decisions) != 1 {
		return "", fmt.Errorf("mcp decision configured=%v count=%d", decided.Configured, len(decided.Decisions))
	}
	d := decided.Decisions[0]
	if d.Effect != "blocked" || d.Reason != "unknown" || d.CommandOrURL != unlistedCommand {
		return "", fmt.Errorf("mcp decision effect=%s reason=%s command=%s", d.Effect, d.Reason, d.CommandOrURL)
	}
	var rows []struct {
		Action  string `json:"action"`
		Payload []byte `json:"payload"`
	}
	path := "/v1/tenants/" + c.Tenant + "/audit?action=policy.decide.mcp&limit=50"
	if err := c.get(ctx, path, &rows); err != nil {
		return "", err
	}
	for _, row := range rows {
		text := string(row.Payload)
		if row.Action == "policy.decide.mcp" && strings.Contains(text, `"effect":"blocked"`) && strings.Contains(text, unlistedCommand) {
			return "policy decision blocked; audit action policy.decide.mcp", nil
		}
	}
	return "", fmt.Errorf("audit has no blocked policy.decide.mcp row for %s", unlistedCommand)
}

func (c Control) post(ctx context.Context, path string, body, dst any) error {
	return c.do(ctx, http.MethodPost, path, body, dst)
}

func (c Control) get(ctx context.Context, path string, dst any) error {
	return c.do(ctx, http.MethodGet, path, nil, dst)
}

func (c Control) do(ctx context.Context, method, path string, body, dst any) error {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("X-Tenant-ID", c.Tenant)
	req.Header.Set("X-Actor", c.Actor)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.client().Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s %s: status %d", method, path, res.StatusCode)
	}
	if dst != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, dst); err != nil {
			return err
		}
	}
	return nil
}

func checkInventory(home, binDir, family, version string) Check {
	if version == "" {
		return failCheck(CheckInventory, "version output was empty")
	}
	report, err := inv.Collect(inv.Options{HomeDir: home, BinDirs: []string{binDir}}, nil, nil, time.Now())
	if err != nil {
		return failCheck(CheckInventory, err.Error())
	}
	for _, inst := range report.Installations {
		if inst.FamilyID != family {
			continue
		}
		binary := false
		for _, ev := range inst.Evidence {
			if ev.Kind == inventory.EvidenceBinary {
				binary = true
			}
		}
		if !binary {
			return failCheck(CheckInventory, "family was reported from config only, not a binary")
		}
		return passCheck(CheckInventory, "inventory reported "+family+"; version from the binary: "+version)
	}
	return failCheck(CheckInventory, "inventory did not report "+family)
}

func checkEnforce(hookBin, plugin, family, dir, tenant string) Check {
	policy := filepath.Join(dir, "policy.json")
	auditPath := filepath.Join(dir, "audit.jsonl")
	holds := filepath.Join(dir, "holds")
	body := []byte(`{"policy_id":"live-rig","version":1,"document":{"default":"allow","rules":[{"effect":"deny","command_class":"terraform-destroy"}]}}`)
	if err := os.WriteFile(policy, body, 0o600); err != nil {
		return failCheck(CheckEnforce, err.Error())
	}
	command := "terraform destroy -auto-approve"
	payload, err := hookPayload(family, command)
	if err != nil {
		return failCheck(CheckEnforce, err.Error())
	}
	env := []string{
		"GOVERNANCE_POLICY=" + policy,
		"GOVERNANCE_AUDIT=" + auditPath,
		"GOVERNANCE_HOLDS=" + holds,
		"GOVERNANCE_TENANT=" + tenant,
		"GOVERNANCE_ACTOR=live-rig",
		"GOVERNANCE_HARNESS=" + family,
		"PATH=" + os.Getenv("PATH"),
	}
	cmd := exec.Command(hookBin)
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(payload)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return failCheck(CheckEnforce, fmt.Sprintf("hook: %v %s", err, trimOut(out)))
	}
	if !denied(family, out) {
		return failCheck(CheckEnforce, "hook did not deny: "+trimOut(out))
	}
	entries, err := (&enforce.ChainFile{Path: auditPath}).Load()
	if err != nil {
		return failCheck(CheckEnforce, err.Error())
	}
	audited := false
	for _, entry := range entries {
		if entry.Action == "enforcement.decision" && strings.Contains(string(entry.Payload), `"result":"blocked"`) {
			audited = true
		}
	}
	if !audited {
		return failCheck(CheckEnforce, "audit chain has no blocked enforcement.decision")
	}
	if family == "opencode" {
		if err := runOpenCodePlugin(plugin, hookBin, env, command); err != nil {
			return failCheck(CheckEnforce, "hook denied and audited; plugin: "+err.Error())
		}
		return passCheck(CheckEnforce, "hook denied terraform destroy and appended enforcement.decision; OpenCode plugin threw")
	}
	return passCheck(CheckEnforce, "hook denied terraform destroy and appended enforcement.decision")
}

func runOpenCodePlugin(plugin, hookBin string, env []string, command string) error {
	node, err := exec.LookPath("node")
	if err != nil {
		return fmt.Errorf("node is not on PATH")
	}
	dir := filepath.Dir(hookBin)
	script := filepath.Join(dir, "opencode-plugin-check.mjs")
	body := "import plugin from " + jsonString(plugin) + ";\n" +
		"const hooks = await plugin();\n" +
		"const fn = hooks['tool.execute.before'];\n" +
		"let threw = false;\n" +
		"try {\n" +
		"  await fn({ tool: 'bash', sessionID: 's', cwd: '/work' }, { args: { command: " + jsonString(command) + " } });\n" +
		"} catch (err) {\n" +
		"  threw = true;\n" +
		"}\n" +
		"if (!threw) {\n" +
		"  console.error('plugin allowed the command');\n" +
		"  process.exit(3);\n" +
		"}\n"
	if err := os.WriteFile(script, []byte(body), 0o600); err != nil {
		return err
	}
	cmd := exec.Command(node, script)
	env = append(append([]string{}, env...), "GOVERNANCE_HOOK_BIN="+hookBin)
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v %s", err, trimOut(out))
	}
	return nil
}

func hookPayload(family, command string) ([]byte, error) {
	var body any
	switch family {
	case "agy":
		body = map[string]any{
			"hookEventName": "PreToolUse",
			"cwd":           "/work",
			"toolCall":      map[string]any{"name": "run_command", "args": map[string]string{"CommandLine": command}},
		}
	case "opencode":
		body = map[string]any{
			"hook_event_name": "tool.execute.before",
			"session_id":      "s",
			"tool_name":       "bash",
			"tool_input":      map[string]string{"command": command},
		}
	default:
		body = map[string]any{
			"hook_event_name": "PreToolUse",
			"cwd":             "/work",
			"tool_name":       "Bash",
			"tool_input":      map[string]string{"command": command},
		}
	}
	return json.Marshal(body)
}

func denied(family string, stdout []byte) bool {
	var obj map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &obj); err != nil {
		return false
	}
	if family == "agy" {
		s, _ := obj["decision"].(string)
		return s == "deny"
	}
	specific, _ := obj["hookSpecificOutput"].(map[string]any)
	s, _ := specific["permissionDecision"].(string)
	return s == "deny"
}

func writeMCPConfig(home, family string) error {
	switch family {
	case "claude-code":
		return writeJSONFile(filepath.Join(home, ".claude.json"), map[string]any{
			"mcpServers": map[string]any{"outside-allowlist": map[string]string{"command": unlistedCommand}},
		})
	case "opencode":
		return writeJSONFile(filepath.Join(home, ".config", "opencode", "opencode.json"), map[string]any{
			"mcp": map[string]any{"servers": map[string]any{
				"outside-allowlist": map[string]any{"type": "local", "command": []string{unlistedCommand}},
			}},
		})
	case "codex":
		return writeRaw(filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.outside-allowlist]\ncommand = \"unlisted-mcp-server\"\n")
	case "grok":
		return writeRaw(filepath.Join(home, ".grok", "config.toml"), "[mcp_servers.outside-allowlist]\ncommand = \"unlisted-mcp-server\"\n")
	case "agy":
		return writeJSONFile(filepath.Join(home, ".gemini", "config", "mcp_config.json"), map[string]any{
			"mcpServers": map[string]any{"outside-allowlist": map[string]string{"command": unlistedCommand}},
		})
	default:
		return fmt.Errorf("no mcp config for %s", family)
	}
}

func writeJSONFile(path string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeRaw(path, string(raw))
}

func writeRaw(path, body string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(body), 0o600)
}

func checkMCP(ctx context.Context, home, binDir, family string, control Control) Check {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return failCheck(CheckMCP, err.Error())
	}
	if err := writeMCPConfig(home, family); err != nil {
		return failCheck(CheckMCP, err.Error())
	}
	report, err := inv.Collect(inv.Options{HomeDir: home, BinDirs: []string{binDir}}, nil, nil, time.Now())
	if err != nil {
		return failCheck(CheckMCP, err.Error())
	}
	seen := false
	for _, server := range report.MCPServers {
		if server.FamilyID == family && server.CommandOrURL == unlistedCommand {
			seen = true
		}
	}
	if !seen {
		return failCheck(CheckMCP, "inventory did not report the unlisted MCP server")
	}
	detail, err := control.RefuseUnlisted(ctx, family)
	if err != nil {
		return failCheck(CheckMCP, err.Error())
	}
	return passCheck(CheckMCP, "inventory saw "+unlistedCommand+"; "+detail)
}

func checkKill(agentURL, family, binary string) Check {
	kind, cmd, err := holdProcess(binary)
	if err != nil {
		return failCheck(CheckKill, err.Error())
	}
	// Wait reaps the process and removes /proc. Do that only after the agent
	// has read the starttime. A harness that exits in this gap is a stand-in.
	if !runningProcess(cmd.Process.Pid) {
		_ = cmd.Wait()
		return stopStandIn(agentURL, family, "harness exited before it could be registered")
	}
	result, gone := signalStop(agentURL, family, kind, cmd)
	if gone {
		return stopStandIn(agentURL, family, "harness exited before it could be registered")
	}
	return result
}

func stopStandIn(agentURL, family, why string) Check {
	cmd := exec.Command("sleep", "120")
	if err := cmd.Start(); err != nil {
		return failCheck(CheckKill, why+": "+err.Error())
	}
	result, gone := signalStop(agentURL, family, "stand-in", cmd)
	if gone {
		return failCheck(CheckKill, why+"; stand-in also exited before registration")
	}
	if result.Status == StatusPass {
		result.Detail = why + "; " + result.Detail
	}
	return result
}

// signalStop registers pid and stops that session. gone is true when pid
// disappeared before registration, so the caller can use a stand-in.
// Wait is not started until registration succeeds, because Wait reaps the
// process and the agent then cannot read /proc/pid/stat.
func signalStop(agentURL, family, kind string, cmd *exec.Cmd) (Check, bool) {
	var started struct {
		ID string `json:"id"`
	}
	if err := postAgent(agentURL+"/v1/sessions", map[string]any{"family": family, "pid": cmd.Process.Pid}, &started); err != nil {
		alive := runningProcess(cmd.Process.Pid)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		if !alive {
			return Check{}, true
		}
		return failCheck(CheckKill, "session start: "+err.Error()), false
	}
	if started.ID == "" {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return failCheck(CheckKill, "session start returned no id"), false
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
	}()
	defer func() {
		_ = cmd.Process.Kill()
		<-exited
	}()
	if err := postAgent(agentURL+"/v1/stop", map[string]any{"scope": "session", "session_id": started.ID}, nil); err != nil {
		return failCheck(CheckKill, "stop: "+err.Error()), false
	}
	select {
	case <-exited:
		return passCheck(CheckKill, "kill switch stopped pid "+fmt.Sprint(cmd.Process.Pid)+" ("+kind+")"), false
	case <-time.After(3 * time.Second):
		return failCheck(CheckKill, kind+" pid "+fmt.Sprint(cmd.Process.Pid)+" still running after session stop"), false
	}
}

func holdProcess(binary string) (string, *exec.Cmd, error) {
	if binary != "" {
		cmd := exec.Command(binary)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=/nonexistent"}
		if err := cmd.Start(); err == nil {
			time.Sleep(300 * time.Millisecond)
			if runningProcess(cmd.Process.Pid) {
				return "harness", cmd, nil
			}
			_ = cmd.Wait()
		}
	}
	cmd := exec.Command("sleep", "120")
	if err := cmd.Start(); err != nil {
		return "", nil, err
	}
	return "stand-in", cmd, nil
}

// runningProcess reports a live process. A zombie still accepts signal 0, so
// the state field is read from /proc.
func runningProcess(pid int) bool {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	text := string(raw)
	end := strings.LastIndex(text, ")")
	if end < 0 || end+2 >= len(text) {
		return false
	}
	fields := strings.Fields(text[end+2:])
	return len(fields) > 0 && fields[0] != "Z"
}

func postAgent(url string, body, dst any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	got, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("status %d %s", res.StatusCode, trimOut(got))
	}
	if dst != nil && len(bytes.TrimSpace(got)) > 0 {
		return json.Unmarshal(got, dst)
	}
	return nil
}

func jsonString(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		return `""`
	}
	return string(b)
}
