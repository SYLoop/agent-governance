package observability

import (
	"context"
	"errors"
	"strings"

	"github.com/yansigit/agent-governance/contracts/redact"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/trace"
)

// denied attribute keys are never recorded, even as a redacted placeholder.
// The last dotted segment is what is checked, so kill.command_id is kept
// and prompt is not.
var deniedSegments = map[string]struct{}{
	"prompt":        {},
	"prompts":       {},
	"completion":    {},
	"completions":   {},
	"messages":      {},
	"message":       {},
	"content":       {},
	"tool_input":    {},
	"tool_output":   {},
	"arguments":     {},
	"argument":      {},
	"args":          {},
	"payload":       {},
	"command":       {},
	"authorization": {},
	"cookie":        {},
	"set_cookie":    {},
	"password":      {},
	"passwd":        {},
	"pwd":           {},
	"secret":        {},
	"api_key":       {},
	"apikey":        {},
	"access_token":  {},
	"refresh_token": {},
	"client_secret": {},
	"credential":    {},
	"credentials":   {},
	"token":         {},
	"private_key":   {},
	"body":          {},
	"stdin":         {},
	"stdout":        {},
	"raw_query":     {},
	"url_full":      {},
}

func deniedKey(key string) bool {
	seg := lastSegment(key)
	_, ok := deniedSegments[seg]
	return ok
}

func lastSegment(key string) string {
	k := strings.ToLower(strings.TrimSpace(key))
	k = strings.ReplaceAll(k, "-", "_")
	if i := strings.LastIndex(k, "."); i >= 0 {
		k = k[i+1:]
	}
	if i := strings.LastIndex(k, "/"); i >= 0 {
		k = k[i+1:]
	}
	return k
}

func filterAttrs(attrs []attribute.KeyValue) []attribute.KeyValue {
	if len(attrs) == 0 {
		return nil
	}
	out := make([]attribute.KeyValue, 0, len(attrs))
	for _, kv := range attrs {
		if deniedKey(string(kv.Key)) {
			continue
		}
		switch kv.Value.Type() {
		case attribute.STRING:
			kv.Value = attribute.StringValue(redact.Text(kv.Value.AsString()))
		case attribute.STRINGSLICE:
			in := kv.Value.AsStringSlice()
			cp := make([]string, len(in))
			for i, s := range in {
				cp[i] = redact.Text(s)
			}
			kv.Value = attribute.StringSliceValue(cp)
		}
		out = append(out, kv)
	}
	return out
}

// safeSpan drops secret and payload attributes before they reach the SDK span.
type safeSpan struct {
	trace.Span
}

func (s safeSpan) SetAttributes(kv ...attribute.KeyValue) {
	if s.Span == nil {
		return
	}
	filtered := filterAttrs(kv)
	if len(filtered) == 0 {
		return
	}
	s.Span.SetAttributes(filtered...)
}

func (s safeSpan) SetName(name string) {
	if s.Span == nil {
		return
	}
	s.Span.SetName(redact.Text(name))
}

func (s safeSpan) SetStatus(code codes.Code, description string) {
	if s.Span == nil {
		return
	}
	s.Span.SetStatus(code, redact.Text(description))
}

func (s safeSpan) AddEvent(name string, _ ...trace.EventOption) {
	if s.Span == nil {
		return
	}
	// Event options can carry the payload. The name is kept, redacted.
	s.Span.AddEvent(redact.Text(name))
}

func (s safeSpan) RecordError(err error, _ ...trace.EventOption) {
	if s.Span == nil || err == nil {
		return
	}
	s.Span.RecordError(errors.New(redact.Text(err.Error())))
}

func (s safeSpan) AddLink(link trace.Link) {
	if s.Span == nil {
		return
	}
	link.Attributes = filterAttrs(link.Attributes)
	s.Span.AddLink(link)
}

func (s safeSpan) End(options ...trace.SpanEndOption) {
	if s.Span == nil {
		return
	}
	s.Span.End(options...)
}

// redactLogs rewrites a log record before a later processor exports it.
type redactLogs struct{}

func (redactLogs) Enabled(context.Context, sdklog.EnabledParameters) bool { return true }

func (redactLogs) OnEmit(_ context.Context, rec *sdklog.Record) error {
	if rec == nil {
		return nil
	}
	if rec.Body().Type() == attribute.STRING {
		rec.SetBody(attribute.StringValue(redact.Text(rec.Body().AsString())))
	}
	var kept []attribute.KeyValue
	rec.WalkAttributes(func(kv attribute.KeyValue) bool {
		if deniedKey(string(kv.Key)) {
			return true
		}
		switch kv.Value.Type() {
		case attribute.STRING:
			kv.Value = attribute.StringValue(redact.Text(kv.Value.AsString()))
		case attribute.STRINGSLICE:
			in := kv.Value.AsStringSlice()
			cp := make([]string, len(in))
			for i, s := range in {
				cp[i] = redact.Text(s)
			}
			kv.Value = attribute.StringSliceValue(cp)
		}
		kept = append(kept, kv)
		return true
	})
	rec.SetAttributes(kept...)
	return nil
}

func (redactLogs) Shutdown(context.Context) error { return nil }

func (redactLogs) ForceFlush(context.Context) error { return nil }
