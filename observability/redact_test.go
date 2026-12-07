package observability

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/yansigit/agent-governance/contracts/redact"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestSpanDropsSecretsPromptsAndToolPayloads(t *testing.T) {
	mem := InstallMemory("redact")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })

	prompt := "PROMPT-BODY-DO-NOT-EXPORT"
	payload := "TOOL-PAYLOAD-DO-NOT-EXPORT"
	key := "sk-" + strings.Repeat("e", 24)
	note := "blocked because " + key

	ctx, span := Start(context.Background(), "policy.evaluate",
		attribute.String("prompt", prompt),
		attribute.String("tool_input", payload),
		attribute.String("arguments", "cat /etc/shadow "+payload),
		attribute.String("authorization", "Bearer "+key),
		attribute.String("policy.note", note),
		attribute.String("policy.effect", "deny"),
	)
	span.AddEvent("tool.call", trace.WithAttributes(attribute.String("payload", payload)))
	span.RecordError(errors.New("upstream " + key))
	span.End()

	if TraceParent(ctx) == "" {
		t.Fatal("traceparent empty")
	}
	text := spanText(mem.Spans.Ended())
	for _, secret := range []string{prompt, payload, key, "shadow"} {
		if strings.Contains(text, secret) {
			t.Fatalf("span text contains %q\n%s", secret, text)
		}
	}
	if !strings.Contains(text, "policy.effect") || !strings.Contains(text, "deny") {
		t.Fatalf("effect missing:\n%s", text)
	}
	if !strings.Contains(text, redact.Placeholder) {
		t.Fatalf("redacted note missing placeholder:\n%s", text)
	}
}

func TestLogDropsSecretsAndPayloads(t *testing.T) {
	mem := InstallMemory("redact-log")
	t.Cleanup(func() { _ = mem.Shutdown(context.Background()) })

	prompt := "PROMPT-BODY-DO-NOT-EXPORT"
	key := "sk-" + strings.Repeat("e", 24)
	Info(context.Background(), "operator note "+key,
		"prompt", prompt,
		"tool_input", "TOOL-PAYLOAD-DO-NOT-EXPORT",
		"policy.effect", "deny",
		"detail", "token="+key,
	)
	joined := strings.Join(append(mem.Bodies(), mem.LogAttrs()...), "\n")
	for _, secret := range []string{prompt, "TOOL-PAYLOAD-DO-NOT-EXPORT", key} {
		if strings.Contains(joined, secret) {
			t.Fatalf("log contains %q\n%s", secret, joined)
		}
	}
	if !strings.Contains(joined, redact.Placeholder) {
		t.Fatalf("log missing placeholder:\n%s", joined)
	}
	if !strings.Contains(joined, "policy.effect=deny") {
		t.Fatalf("effect attr missing:\n%s", joined)
	}
}

func spanText(spans []sdktrace.ReadOnlySpan) string {
	var b strings.Builder
	for _, sp := range spans {
		b.WriteString(sp.Name())
		b.WriteByte('\n')
		for _, a := range sp.Attributes() {
			b.WriteString(string(a.Key))
			b.WriteByte('=')
			b.WriteString(a.Value.String())
			b.WriteByte('\n')
		}
		for _, ev := range sp.Events() {
			b.WriteString(ev.Name)
			b.WriteByte('\n')
			for _, a := range ev.Attributes {
				b.WriteString(string(a.Key))
				b.WriteByte('=')
				b.WriteString(a.Value.String())
				b.WriteByte('\n')
			}
		}
		b.WriteString(sp.Status().Description)
		b.WriteByte('\n')
	}
	return b.String()
}
