package api

import (
	"context"
	"encoding/json"

	"github.com/yansigit/agent-governance/observability"
	"github.com/yansigit/agent-governance/services/messaging"
)

// eventPublisher is the subset of the messaging bus the handlers call.
type eventPublisher interface {
	Publish(context.Context, messaging.Event) error
}

func (s *Server) emit(ctx context.Context, event messaging.Event) {
	if s == nil || s.Events == nil || event.ID == "" {
		return
	}
	if err := s.Events.Publish(ctx, event); err != nil {
		observability.Info(ctx, "agent event publish failed", "kind", string(event.Kind), "id", event.ID, "error", err.Error())
	}
}

func (s *Server) emitKill(ctx context.Context, tenantID, action string, cmdID, scope, scopeID string) {
	payload, err := json.Marshal(map[string]string{
		"command_id": cmdID,
		"scope":      scope,
		"scope_id":   scopeID,
		"action":     action,
	})
	if err != nil {
		return
	}
	s.emit(ctx, messaging.Event{
		ID:       cmdID + ":" + action,
		Kind:     messaging.KindKill,
		TenantID: tenantID,
		Group:    tenantID,
		Payload:  payload,
	})
}

func (s *Server) emitAudit(ctx context.Context, tenantID, action, target string, payload []byte) {
	body, err := json.Marshal(map[string]string{
		"action":  action,
		"target":  target,
		"payload": string(payload),
	})
	if err != nil {
		return
	}
	s.emit(ctx, messaging.Event{
		ID:       tenantID + ":" + action + ":" + s.now().UTC().Format("20060102150405.000000000"),
		Kind:     messaging.KindAudit,
		TenantID: tenantID,
		Group:    tenantID,
		Payload:  body,
	})
}
