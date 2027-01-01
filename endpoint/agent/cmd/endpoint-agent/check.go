package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/SYLoop/agent-governance/endpoint/agent/enforce"
	"github.com/SYLoop/agent-governance/endpoint/agent/enrol"
)

// runCheck fails unless every governance-hook registered in the home directory
// blocks a dangerous call by policy and the kill poller runs for this endpoint.
// shortcut: it runs the registered command, not the harness, so a matcher that
// skips the shell tool is not seen. Use testrig's live level for that.
func runCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	dir := fs.String("state-dir", defaultStateDir(), "enrolment state directory")
	_ = fs.Parse(args)
	st, _, _, _, err := enrol.ReadState(*dir)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if err := errors.Join(checkHooks(home), checkPoller(st.EndpointID)); err != nil {
		return fmt.Errorf("this machine is NOT protected:\n%w", err)
	}
	return nil
}

func checkHooks(home string) error {
	// Only the config paths are used; the other fields need any value.
	frags, err := enforce.InstallFragments("-", "-", "-", "-", "-")
	if err != nil {
		return err
	}
	registered := false
	var errs []error
	for _, frag := range frags {
		commands, err := hookCommands(home, frag)
		if err != nil {
			errs = append(errs, fmt.Errorf("hook %s: %w", frag.Path, err))
			continue
		}
		if len(commands) == 0 {
			fmt.Printf("hook %s (%s): not registered\n", frag.Path, frag.Family)
			continue
		}
		registered = true
		for _, command := range commands {
			if err := proveBlock(command, frag.Path); err != nil {
				errs = append(errs, fmt.Errorf("hook %s: %w", frag.Path, err))
				continue
			}
			fmt.Printf("hook %s (%s): policy blocked terraform destroy\n", frag.Path, frag.Family)
		}
	}
	if !registered {
		errs = append(errs, fmt.Errorf("governance-hook is not registered in any harness config under %s", home))
	}
	return errors.Join(errs...)
}

// hookCommands returns the registered commands that run before a shell call.
func hookCommands(home string, frag enforce.HookInstall) ([]string, error) {
	if frag.Family == "opencode" {
		for _, name := range []string{"opencode.json", "opencode.jsonc"} {
			raw, err := os.ReadFile(filepath.Join(home, ".config", "opencode", name))
			if err == nil && bytes.Contains(raw, []byte("opencode/plugin.mjs")) {
				return []string{`GOVERNANCE_HARNESS=opencode "${GOVERNANCE_HOOK_BIN:?is not set}"`}, nil
			}
		}
		return nil, nil
	}
	raw, err := os.ReadFile(filepath.Join(home, frag.Path))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var config any
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	var commands []string
	var walk func(node any, inEvent bool)
	walk = func(node any, inEvent bool) {
		switch v := node.(type) {
		case []any:
			for _, item := range v {
				walk(item, inEvent)
			}
		case map[string]any:
			for key, item := range v {
				command, ok := item.(string)
				if ok && inEvent && key == "command" && strings.Contains(command, "governance-hook") && !slices.Contains(commands, command) {
					commands = append(commands, command)
				}
				walk(item, inEvent || key == "PreToolUse" || key == "beforeShellExecution")
			}
		}
	}
	walk(config, false)
	return commands, nil
}

// proveBlock sends the hook a dangerous call. The hook decides and never runs it.
// A fail-closed deny is not proof, so the reason must name a policy.
func proveBlock(command, path string) error {
	payload := `{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"terraform destroy"}}`
	if path == ".cursor/hooks.json" {
		payload = `{"hook_event_name":"beforeShellExecution","command":"terraform destroy"}`
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.WaitDelay = time.Second
	cmd.Env = append(os.Environ(), "GOVERNANCE_HOLD_TIMEOUT=1s")
	cmd.Stdin = strings.NewReader(payload)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("hook did not run: %w %s", err, strings.TrimSpace(stderr.String()))
	}
	text := string(out)
	denied := strings.Contains(text, `"permissionDecision":"deny"`) || strings.Contains(text, `"permission":"deny"`) || strings.Contains(text, `"decision":"deny"`)
	if !denied || !strings.Contains(text, " by policy ") {
		return fmt.Errorf("policy did not block terraform destroy: %s", strings.TrimSpace(text))
	}
	return nil
}

func checkPoller(endpointID string) error {
	out, err := exec.Command("ps", "-axww", "-o", "args=").Output()
	if err != nil {
		return fmt.Errorf("kill poller: cannot list processes: %w", err)
	}
	for line := range strings.Lines(string(out)) {
		// " -c " is a shell whose script only mentions the poller.
		if !strings.Contains(line, " -c ") && strings.Contains(line, "-control-url") && strings.Contains(line, endpointID) {
			fmt.Println("kill poller: running")
			return nil
		}
	}
	return fmt.Errorf("kill poller (endpoint/agent/cmd/agent) is not running for endpoint %s", endpointID)
}
