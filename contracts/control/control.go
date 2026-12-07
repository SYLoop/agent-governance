package control

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	// ScopeTenant stops every session in the tenant and blocks new ones.
	ScopeTenant = "tenant"
	// ScopeTeam stops every session on endpoints in one team and blocks new ones.
	ScopeTeam = "team"
	// ScopeEndpoint stops every session on one machine and blocks new ones.
	ScopeEndpoint = "endpoint"
	// ScopeSession stops one harness session. It does not block other sessions.
	ScopeSession = "session"

	// StateRunning is a session the endpoint is allowed to keep.
	StateRunning = "running"
	// StateKilled is a session stopped by a kill switch.
	StateKilled = "killed"

	// EventSessionStart is emitted when the endpoint opens a session.
	EventSessionStart = "session.start"
	// EventSessionStop is emitted when a session ends.
	EventSessionStop = "session.stop"
	// EventToolCall is a metadata event. Arguments are redacted on the endpoint.
	EventToolCall = "tool.call"
)

// ParseScope accepts tenant, team, endpoint, or session.
func ParseScope(s string) (string, error) {
	s = strings.TrimSpace(s)
	switch s {
	case ScopeTenant, ScopeTeam, ScopeEndpoint, ScopeSession:
		return s, nil
	default:
		return "", fmt.Errorf("invalid scope")
	}
}

// ValidKind reports whether k is a session-event kind this plane accepts.
func ValidKind(k string) bool {
	switch k {
	case EventSessionStart, EventSessionStop, EventToolCall:
		return true
	default:
		return false
	}
}

// Command is one kill switch. Created is true only on the call that inserted it.
type Command struct {
	ID          string     `json:"id"`
	Scope       string     `json:"scope"`
	ScopeID     string     `json:"scope_id"`
	Reason      string     `json:"reason,omitempty"`
	Actor       string     `json:"actor,omitempty"`
	IssuedAt    time.Time  `json:"issued_at"`
	ReleasedAt  *time.Time `json:"released_at,omitempty"`
	Created     bool       `json:"created,omitempty"`
	TraceParent string     `json:"traceparent,omitempty"`
}

// Block is an active tenant or endpoint switch the agent must enforce.
type Block struct {
	CommandID string    `json:"command_id"`
	Scope     string    `json:"scope"`
	ScopeID   string    `json:"scope_id"`
	IssuedAt  time.Time `json:"issued_at"`
}

// View is one control-stream snapshot for an endpoint.
// AsOf is the control-plane clock when the snapshot was read.
type View struct {
	AsOf     time.Time `json:"as_of"`
	Blocks   []Block   `json:"blocks"`
	Commands []Command `json:"commands"`
}

// AckRequest is the endpoint confirming it applied a command.
type AckRequest struct {
	CommandID         string    `json:"command_id"`
	StoppedSessionIDs []string  `json:"stopped_session_ids"`
	StoppedAt         time.Time `json:"stopped_at"`
}

// Ack is the stored result of an acknowledgement.
type Ack struct {
	CommandID         string    `json:"command_id"`
	EndpointID        string    `json:"endpoint_id"`
	StoppedSessionIDs []string  `json:"stopped_session_ids"`
	StoppedAt         time.Time `json:"stopped_at"`
	AckedAt           time.Time `json:"acked_at"`
	Seconds           float64   `json:"seconds"`
	First             bool      `json:"first"`
}

// Session is one harness session known to the control plane.
type Session struct {
	ID         string     `json:"id"`
	TenantID   string     `json:"tenant_id,omitempty"`
	EndpointID string     `json:"endpoint_id"`
	Family     string     `json:"family"`
	State      string     `json:"state"`
	EndReason  string     `json:"end_reason,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
}

// Event is one redacted session event.
type Event struct {
	ID         string          `json:"id"`
	EndpointID string          `json:"endpoint_id,omitempty"`
	SessionID  string          `json:"session_id,omitempty"`
	Kind       string          `json:"kind"`
	OccurredAt time.Time       `json:"occurred_at"`
	Payload    json.RawMessage `json:"payload"`
	ReceivedAt time.Time       `json:"received_at,omitempty"`
}
