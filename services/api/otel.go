package api

import (
	"context"
	"sync"

	"github.com/yansigit/agent-governance/contracts/control"
	"github.com/yansigit/agent-governance/observability"
)

// traceLinks keeps the W3C traceparent of a kill command in this process.
// The command row does not store it. A restart drops the link.
type traceLinks struct {
	mu sync.Mutex
	m  map[string]string
}

func (t *traceLinks) put(id, traceParent string) {
	if t == nil || id == "" || traceParent == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[string]string{}
	}
	t.m[id] = traceParent
}

func (t *traceLinks) get(id string) string {
	if t == nil || id == "" {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.m[id]
}

func (s *Server) stampKill(ctx context.Context, cmd *control.Command) {
	if cmd == nil {
		return
	}
	cmd.TraceParent = observability.TraceParent(ctx)
	s.traces.put(cmd.ID, cmd.TraceParent)
}

func (s *Server) attachTraces(view *control.View) {
	if view == nil {
		return
	}
	for i := range view.Commands {
		if view.Commands[i].TraceParent == "" {
			view.Commands[i].TraceParent = s.traces.get(view.Commands[i].ID)
		}
	}
}
