package policy

import (
	"context"
	"time"
)

// Receipt is one endpoint's copy of a pushed policy version.
type Receipt struct {
	ID           string    `json:"id"`
	AssignmentID string    `json:"assignment_id"`
	EndpointID   string    `json:"endpoint_id"`
	Version      int       `json:"version"`
	PushedAt     time.Time `json:"pushed_at"`
}

// PushResult is the outcome of pushing an assignment to the endpoints in its scope.
type PushResult struct {
	Receipts []Receipt `json:"receipts"`
	Pending  int       `json:"pending"`
}

// AckResult is one endpoint applying a pushed version.
// First is false when the receipt was already acked. Callers must not
// observe propagation twice for the same receipt.
type AckResult struct {
	PushID     string    `json:"push_id"`
	EndpointID string    `json:"endpoint_id"`
	Version    int       `json:"version"`
	PushedAt   time.Time `json:"pushed_at"`
	AckedAt    time.Time `json:"acked_at"`
	Seconds    float64   `json:"seconds"`
	First      bool      `json:"first"`
}

// Controller is how the gateway and the API push policy and record acks.
type Controller interface {
	Push(ctx context.Context, tenantID, actor, assignmentID string, at time.Time) (PushResult, error)
	Ack(ctx context.Context, tenantID, actor, pushID string, at time.Time) (AckResult, error)
}
