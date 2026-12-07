package messaging

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Kind is the agent-event class. NATS subjects and SNS topics are chosen from it.
type Kind string

const (
	KindKill     Kind = "kill"
	KindApproval Kind = "approval"
	KindAudit    Kind = "audit"
	KindAlert    Kind = "alert"
)

// Event is one agent event. Group is the ordering key: a NATS subject token
// and an SQS FIFO message group. An empty Group uses TenantID.
type Event struct {
	ID       string
	Kind     Kind
	TenantID string
	Group    string
	Payload  []byte
}

// Subject returns prefix.kind.group. The group defaults to the tenant, then "_".
func (e Event) Subject(prefix string) (string, error) {
	if e.ID == "" || len(e.ID) > 128 {
		return "", errors.New("event id must be 1 to 128 characters")
	}
	switch e.Kind {
	case KindKill, KindApproval, KindAudit, KindAlert:
	default:
		return "", fmt.Errorf("unknown event kind %q", e.Kind)
	}
	if prefix == "" || strings.ContainsAny(prefix, " \t*>") {
		return "", errors.New("subject prefix must be a non-empty token without wildcards")
	}
	group := e.Group
	if group == "" {
		group = e.TenantID
	}
	if group == "" {
		group = "_"
	}
	if strings.ContainsAny(group, " \t*>") {
		return "", errors.New("group must not contain whitespace or wildcards")
	}
	subject := prefix + "." + string(e.Kind) + "." + group
	if len(subject) > 128 {
		return "", errors.New("subject is longer than 128 characters")
	}
	return subject, nil
}

type envelope struct {
	ID       string `json:"id"`
	Kind     Kind   `json:"kind"`
	TenantID string `json:"tenant_id"`
	Group    string `json:"group"`
	Payload  string `json:"payload"`
}

func marshalEvent(prefix string, event Event) (subject string, body []byte, err error) {
	subject, err = event.Subject(prefix)
	if err != nil {
		return "", nil, err
	}
	body, err = json.Marshal(envelope{
		ID:       event.ID,
		Kind:     event.Kind,
		TenantID: event.TenantID,
		Group:    event.Group,
		Payload:  string(event.Payload),
	})
	if err != nil {
		return "", nil, err
	}
	return subject, body, nil
}

func unmarshalEvent(body []byte) (Event, error) {
	var env envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return Event{}, err
	}
	event := Event{
		ID:       env.ID,
		Kind:     env.Kind,
		TenantID: env.TenantID,
		Group:    env.Group,
		Payload:  []byte(env.Payload),
	}
	if _, err := event.Subject("agent-governance"); err != nil {
		return Event{}, err
	}
	return event, nil
}
