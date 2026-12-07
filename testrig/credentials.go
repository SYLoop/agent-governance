package testrig

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// LoadCredentials reads harness credentials from a mounted file and from the
// environment. The file is a JSON object keyed by family id, each value an
// object of environment variable names. An empty string is absent. A non-empty
// environment variable overrides the file. Values are not logged by this package.
//
// The file must be mode 0600 or 0400. A looser file is refused so a secret is
// not treated as "no credentials".
func LoadCredentials(path string, environ []string) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	if path != "" {
		info, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if info.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("credentials file %s is readable by group or other", path)
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var raw map[string]map[string]string
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, fmt.Errorf("credentials file: %w", err)
		}
		for _, spec := range Specs() {
			vals := map[string]string{}
			for _, name := range spec.CredentialEnv {
				if v := strings.TrimSpace(raw[spec.ID][name]); v != "" {
					vals[name] = v
				}
			}
			if len(vals) > 0 {
				out[spec.ID] = vals
			}
		}
	}
	env := map[string]string{}
	for _, item := range environ {
		name, value, ok := strings.Cut(item, "=")
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		env[name] = value
	}
	for _, spec := range Specs() {
		vals := out[spec.ID]
		for _, name := range spec.CredentialEnv {
			if v := strings.TrimSpace(env[name]); v != "" {
				if vals == nil {
					vals = map[string]string{}
				}
				vals[name] = v
			}
		}
		if len(vals) == 0 {
			delete(out, spec.ID)
			continue
		}
		out[spec.ID] = vals
	}
	return out, nil
}

// CredentialNames returns the variable names that are set for family.
// It does not return the values.
func CredentialNames(creds map[string]map[string]string, family string) []string {
	var names []string
	for _, spec := range Specs() {
		if spec.ID != family {
			continue
		}
		for _, name := range spec.CredentialEnv {
			if creds[family][name] != "" {
				names = append(names, name)
			}
		}
	}
	return names
}

func credentialValues(creds map[string]map[string]string) []string {
	var vals []string
	for _, vars := range creds {
		for _, value := range vars {
			if len(value) >= 8 {
				vals = append(vals, value)
			}
		}
	}
	return vals
}

func scrub(text string, secrets []string) string {
	for _, secret := range secrets {
		if secret == "" {
			continue
		}
		text = strings.ReplaceAll(text, secret, "[REDACTED]")
	}
	return text
}
