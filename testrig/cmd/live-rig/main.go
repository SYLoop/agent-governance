package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/yansigit/agent-governance/testrig"
)

func main() {
	level := flag.String("level", "credential-free", "credential-free or live")
	install := flag.Bool("install", false, "install a harness binary when it is not already on PATH")
	outDir := flag.String("out", "testrig/out", "directory for per-harness JSON and SUMMARY.md")
	credFile := flag.String("credentials", os.Getenv("GOVERNANCE_LIVE_CREDENTIALS"), "mounted credentials JSON (mode 0600)")
	flag.Parse()
	if *level != "credential-free" && *level != "live" {
		fmt.Fprintln(os.Stderr, "level must be credential-free or live")
		os.Exit(2)
	}
	root, err := findRoot()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	creds, err := testrig.LoadCredentials(*credFile, os.Environ())
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	absOut, err := filepath.Abs(*outDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	*outDir = absOut
	if err := os.MkdirAll(*outDir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()
	binDir := filepath.Join(*outDir, "bin")
	if err := os.MkdirAll(binDir, 0o700); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	hook := filepath.Join(binDir, "governance-hook")
	agentBin := filepath.Join(binDir, "agent")
	endpointBin := filepath.Join(binDir, "endpoint-agent")
	cpBin := filepath.Join(binDir, "controlplane")
	gwBin := filepath.Join(binDir, "gateway")
	for _, item := range []struct{ dir, pkg, out string }{
		{"endpoint/agent", "./cmd/hook", hook},
		{"endpoint/agent", "./cmd/agent", agentBin},
		{"endpoint/agent", "./cmd/endpoint-agent", endpointBin},
		{"services/api", "./cmd/controlplane", cpBin},
		{"services/gateway", "./cmd/gateway", gwBin},
	} {
		if err := goBuild(root, item.dir, item.pkg, item.out); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	plane, err := bootPlane(ctx, cpBin, gwBin, endpointBin, *outDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "enrolment:", err)
		os.Exit(1)
	}
	defer plane.Close()
	agentURL, agentProc, err := startKillAgent(agentBin, plane, *outDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent:", err)
		os.Exit(1)
	}
	defer func() {
		_ = agentProc.Process.Kill()
		_, _ = agentProc.Process.Wait()
	}()
	prefix := filepath.Join(*outDir, "prefix")
	rigHome := filepath.Join(*outDir, "home")
	if err := os.MkdirAll(prefix, 0o700); err != nil || os.MkdirAll(rigHome, 0o700) != nil {
		fmt.Fprintln(os.Stderr, "workdir")
		os.Exit(1)
	}
	search := append([]string{
		filepath.Join(prefix, "bin"),
		filepath.Join(rigHome, ".local", "bin"),
		filepath.Join(rigHome, ".grok", "bin"),
	}, splitPath()...)
	results := testrig.Run(ctx, testrig.Deps{
		Level: *level, Install: *install, RepoRoot: root, Prefix: prefix, RigHome: rigHome,
		HookBin: hook, Plugin: filepath.Join(root, "endpoint", "agent", "enforce", "opencode", "plugin.mjs"),
		AgentURL: agentURL, Control: plane.Control, Creds: creds, SearchDirs: search, Tenant: plane.TenantID,
	})
	if err := writeResults(*outDir, results); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	enrolment := "enrolled endpoint " + plane.EndpointID + " tenant " + plane.TenantID
	summary := testrig.Summary(*level, enrolment, results)
	if err := os.WriteFile(filepath.Join(*outDir, "SUMMARY.md"), []byte(summary), 0o600); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Print(summary)
	if failed(results, *level) {
		os.Exit(1)
	}
}

func failed(results []testrig.HarnessResult, level string) bool {
	if len(testrig.ModelSkipCountedAsPass(results)) > 0 {
		return true
	}
	for _, result := range results {
		for _, check := range result.Checks {
			if check.Status == testrig.StatusPass {
				continue
			}
			if level == "credential-free" && check.Status == testrig.StatusSkippedNoCredentials {
				continue
			}
			return true
		}
	}
	return false
}

func writeResults(dir string, results []testrig.HarnessResult) error {
	for _, result := range results {
		raw, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		path := filepath.Join(dir, result.Harness+".json")
		if err := os.WriteFile(path, append(raw, '\n'), 0o600); err != nil {
			return err
		}
	}
	return nil
}

func goBuild(root, dir, pkg, out string) error {
	cmd := exec.Command("go", "build", "-o", out, pkg)
	cmd.Dir = filepath.Join(root, dir)
	cmd.Env = os.Environ()
	b, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("build %s: %w\n%s", pkg, err, b)
	}
	if _, err := os.Stat(out); err != nil {
		return fmt.Errorf("build %s did not write %s", pkg, out)
	}
	return nil
}

func findRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.work")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("go.work not found from %s", dir)
		}
		dir = parent
	}
}

func splitPath() []string {
	return filepath.SplitList(os.Getenv("PATH"))
}
