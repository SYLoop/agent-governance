package redact

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestTextLeavesBenign(t *testing.T) {
	samples := []string{
		"token count is 4096",
		"the password policy requires 12 characters",
		"api_key is not set",
		"Bearer",
		"Bearer token",
		"AKIA1234",
		"sk-short",
		"file path /home/dev/.ssh/config",
		"model claude-opus",
		"https://example.com/docs",
		"user@localhost",
		"2026-12-06",
		"port 8080",
		"sha256 abcdef0123",
		"session started for family claude-code",
		"4242424242424241",
	}
	for _, s := range samples {
		if got := Text(s); got != s {
			t.Errorf("Text(%q) = %q", s, got)
		}
	}
}

func TestTextRedactsSecretsAndPII(t *testing.T) {
	awsAccess := "AKIA" + "IOSFODNN7EXAMPLE"
	awsSecret := "wJalrXUtnFEMI" + "/K7MDENG/bPxRfiCYEXAMPLEKEY"
	gh := "ghp_" + strings.Repeat("a", 36)
	pat := "github_pat_" + strings.Repeat("b", 22)
	gl := "glpat-" + strings.Repeat("c", 20)
	slack := "xoxb-" + "123456789012-" + strings.Repeat("d", 16)
	openai := "sk-" + strings.Repeat("e", 24)
	anthropic := "sk-ant-" + strings.Repeat("f", 24)
	jwt := "eyJhbGciOiJub25lIn0" + ".eyJzdWIiOiJ0ZXN0In0" + ".signaturexx"
	pem := "-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----"
	samples := []string{
		awsAccess,
		"aws_secret_access_key=" + awsSecret,
		gh,
		pat,
		gl,
		slack,
		openai,
		anthropic,
		"Bearer " + jwt,
		jwt,
		pem,
		"password=hunter2secret",
		"api_key: abcd1234efgh",
		"token=abcdefghijkl",
		"ada@example.com",
		"111-22-3333",
		"4111111111111111",
		"4111 1111 1111 1111",
		"202-555-0123",
		"+1 202 555 0199",
		"postgres://app:s3cret-pass@db.internal:5432/app",
	}
	for _, s := range samples {
		got := Text(s)
		if strings.Contains(got, "hunter2secret") || strings.Contains(got, awsAccess) ||
			strings.Contains(got, awsSecret) || strings.Contains(got, gh) ||
			strings.Contains(got, "s3cret-pass") || strings.Contains(got, "4111111111111111") ||
			strings.Contains(got, "ada@example.com") || strings.Contains(got, "111-22-3333") ||
			strings.Contains(got, jwt) || strings.Contains(got, "BEGIN PRIVATE KEY") {
			t.Errorf("secret survived in %q -> %q", s, got)
		}
		if !strings.Contains(got, Placeholder) && !strings.Contains(got, "Bearer "+Placeholder) {
			t.Errorf("Text(%q) = %q, want placeholder", s, got)
		}
	}
	conn := Text("postgres://app:s3cret-pass@db.internal:5432/app")
	if !strings.Contains(conn, "db.internal:5432/app") {
		t.Fatalf("host stripped: %s", conn)
	}
	assign := Text("password=hunter2secret")
	if assign != "password="+Placeholder {
		t.Fatalf("assign = %q", assign)
	}
}

func TestJSONRedactsValuesAndKeepsBenign(t *testing.T) {
	awsAccess := "AKIA" + "IOSFODNN7EXAMPLE"
	raw := []byte(`{
		"args": "token count is 4096",
		"note": "the password policy requires 12 characters",
		"path": "/src/main.go",
		"token_count": 4096,
		"token": "4096",
		"url": "https://example.com/docs",
		"password": "hunter2secret",
		"nested": {"cmd": "export AWS_ACCESS_KEY_ID=` + awsAccess + `", "email": "ada@example.com"},
		"cards": ["4111111111111111", "4242424242424241"]
	}`)
	out, err := JSON(raw)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(out), "hunter2secret") || strings.Contains(string(out), awsAccess) ||
		strings.Contains(string(out), "ada@example.com") || strings.Contains(string(out), "4111111111111111") {
		t.Fatalf("secret in json %s", out)
	}
	var doc map[string]any
	if err := json.Unmarshal(out, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["args"] != "token count is 4096" || doc["path"] != "/src/main.go" || doc["url"] != "https://example.com/docs" {
		t.Fatalf("benign fields changed: %s", out)
	}
	if doc["note"] != "the password policy requires 12 characters" {
		t.Fatalf("note = %#v", doc["note"])
	}
	if doc["token"] != "4096" {
		t.Fatalf("token = %#v", doc["token"])
	}
	switch n := doc["token_count"].(type) {
	case float64:
		if n != 4096 {
			t.Fatalf("token_count = %v", n)
		}
	default:
		t.Fatalf("token_count type %T %#v", doc["token_count"], doc)
	}
	if doc["password"] != Placeholder {
		t.Fatalf("password = %#v", doc["password"])
	}
	cards, _ := doc["cards"].([]any)
	if len(cards) != 2 || cards[0] != Placeholder || cards[1] != "4242424242424241" {
		t.Fatalf("cards = %#v", doc["cards"])
	}
	again, err := JSON(out)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(again), awsAccess) || strings.Contains(string(again), "hunter2secret") {
		t.Fatalf("second pass restored a secret: %s", again)
	}
}
