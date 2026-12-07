package observability

import (
	"context"
	"log/slog"
	"sync"

	"github.com/yansigit/agent-governance/contracts/redact"
	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/otel/log"
)

var (
	logMu sync.RWMutex
	base  *slog.Logger
)

// redactHandler drops payload keys and runs string values through redact.Text
// before the next handler sees them.
type redactHandler struct {
	next slog.Handler
}

func (h redactHandler) Enabled(ctx context.Context, level slog.Level) bool {
	if h.next == nil {
		return false
	}
	return h.next.Enabled(ctx, level)
}

func (h redactHandler) Handle(ctx context.Context, rec slog.Record) error {
	if h.next == nil {
		return nil
	}
	out := slog.NewRecord(rec.Time, rec.Level, redact.Text(rec.Message), rec.PC)
	rec.Attrs(func(a slog.Attr) bool {
		if deniedKey(a.Key) {
			return true
		}
		out.AddAttrs(scrubAttr(a))
		return true
	})
	return h.next.Handle(ctx, out)
}

func (h redactHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if h.next == nil {
		return h
	}
	kept := make([]slog.Attr, 0, len(attrs))
	for _, a := range attrs {
		if deniedKey(a.Key) {
			continue
		}
		kept = append(kept, scrubAttr(a))
	}
	return redactHandler{next: h.next.WithAttrs(kept)}
}

func (h redactHandler) WithGroup(name string) slog.Handler {
	if h.next == nil {
		return h
	}
	return redactHandler{next: h.next.WithGroup(name)}
}

func scrubAttr(a slog.Attr) slog.Attr {
	a.Value = a.Value.Resolve()
	switch a.Value.Kind() {
	case slog.KindString:
		a.Value = slog.StringValue(redact.Text(a.Value.String()))
	case slog.KindGroup:
		group := a.Value.Group()
		kept := make([]slog.Attr, 0, len(group))
		for _, g := range group {
			if deniedKey(g.Key) {
				continue
			}
			kept = append(kept, scrubAttr(g))
		}
		a.Value = slog.GroupValue(kept...)
	default:
	}
	return a
}

func setLogger(provider log.LoggerProvider, service string) {
	next := otelslog.NewHandler(service, otelslog.WithLoggerProvider(provider))
	logger := slog.New(redactHandler{next: next})
	logMu.Lock()
	base = logger
	logMu.Unlock()
	slog.SetDefault(logger)
}

func logger() *slog.Logger {
	logMu.RLock()
	l := base
	logMu.RUnlock()
	if l != nil {
		return l
	}
	return slog.New(redactHandler{next: slog.Default().Handler()})
}

// Info writes one redacted log line.
func Info(ctx context.Context, msg string, args ...any) {
	if ctx == nil {
		ctx = context.Background()
	}
	logger().InfoContext(ctx, msg, args...)
}
