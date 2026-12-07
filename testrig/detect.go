package testrig

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Found is a harness binary on disk and the version text it printed.
type Found struct {
	Path    string
	Version string
}

// Locate finds spec's binary under dirs, then on PATH when dirs is nil.
// It does not install.
func Locate(spec Spec, dirs []string) (Found, error) {
	path, err := findBinary(spec, dirs)
	if err != nil {
		return Found{}, err
	}
	version, err := binaryVersion(path, spec.VersionArgs)
	if err != nil {
		return Found{Path: path}, err
	}
	return Found{Path: path, Version: version}, nil
}

// Install fetches spec into prefix (npm) or home (curl installers) and returns
// the binary. dirs is searched after the install locations.
func Install(ctx context.Context, spec Spec, prefix, home string, dirs []string) (Found, error) {
	if spec.NPMPackage != "" {
		cmd := exec.CommandContext(ctx, "npm", "install", "-g", "--prefix", prefix, spec.NPMPackage)
		cmd.Env = MergeEnv(os.Environ(), "HOME="+home)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return Found{}, fmt.Errorf("npm install %s: %w\n%s", spec.NPMPackage, err, trimOut(out))
		}
	}
	if spec.InstallURL != "" {
		if err := runInstaller(ctx, spec, home); err != nil {
			return Found{}, err
		}
	}
	search := []string{
		filepath.Join(prefix, "bin"),
		filepath.Join(home, ".local", "bin"),
		filepath.Join(home, ".grok", "bin"),
		filepath.Join(home, "agy"),
		filepath.Join(home, "agy", "bin"),
	}
	search = append(search, dirs...)
	return Locate(spec, search)
}

func runInstaller(ctx context.Context, spec Spec, home string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	script := filepath.Join(home, spec.ID+"-install.sh")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.InstallURL, nil)
	if err != nil {
		return err
	}
	res, err := (&http.Client{Timeout: 2 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("installer %s: status %d", spec.InstallURL, res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 2<<20))
	if err != nil {
		return err
	}
	if err := os.WriteFile(script, body, 0o700); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "bash", script)
	if spec.ID == "agy" {
		cmd.Args = append(cmd.Args, "--dir", filepath.Join(home, "agy"))
	}
	cmd.Env = MergeEnv(os.Environ(), "HOME="+home)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("installer %s: %w\n%s", spec.InstallURL, err, trimOut(out))
	}
	return nil
}

func findBinary(spec Spec, dirs []string) (string, error) {
	if dirs == nil {
		dirs = filepath.SplitList(os.Getenv("PATH"))
	}
	var missing []string
	for _, name := range spec.Binaries {
		for _, dir := range dirs {
			path := filepath.Join(dir, name)
			info, err := os.Stat(path)
			if err != nil || !info.Mode().IsRegular() || info.Mode()&0o111 == 0 {
				continue
			}
			return path, nil
		}
		missing = append(missing, name)
	}
	return "", fmt.Errorf("binary not found: %s", strings.Join(missing, ", "))
}

func binaryVersion(path string, args []string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	// Keep the version probe off the operator's home. A harness there can
	// block on a login prompt or read MCP config that is not part of the rig.
	cmd.Env = MergeEnv(os.Environ(), "HOME="+os.TempDir(), "CI=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	text := firstLine(stdout.String())
	if text == "" {
		text = firstLine(stderr.String())
	}
	if text == "" {
		if err != nil {
			return "", err
		}
		return "", errors.New("version output was empty")
	}
	if len(text) > 200 {
		text = text[:200]
	}
	return text, nil
}

func firstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return ""
}

// MergeEnv returns base with overrides replacing same-named variables.
// The replacement is removed from base first. Linux keeps the first value
// when a name is repeated, so appending alone would leave the old value.
func MergeEnv(base []string, overrides ...string) []string {
	replace := map[string]string{}
	var order []string
	for _, item := range overrides {
		name, _, ok := strings.Cut(item, "=")
		if !ok || name == "" {
			continue
		}
		if _, seen := replace[name]; !seen {
			order = append(order, name)
		}
		replace[name] = item
	}
	out := make([]string, 0, len(base)+len(order))
	for _, item := range base {
		name, _, ok := strings.Cut(item, "=")
		if ok {
			if _, drop := replace[name]; drop {
				continue
			}
		}
		out = append(out, item)
	}
	for _, name := range order {
		out = append(out, replace[name])
	}
	return out
}

func trimOut(b []byte) string {
	s := string(b)
	if len(s) > 800 {
		return s[len(s)-800:]
	}
	return s
}
