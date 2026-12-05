package gateway

import (
	"context"
	"time"

	"github.com/yansigit/agent-governance/contracts/policy"
	"github.com/yansigit/agent-governance/services/policy/metrics"
)

// Push stores receipts for an assignment and counts them on the propagation gauge.
func Push(ctx context.Context, ctl policy.Controller, m *metrics.Metrics, tenantID, actor, assignmentID string, at time.Time) (policy.PushResult, error) {
	res, err := ctl.Push(ctx, tenantID, actor, assignmentID, at)
	if err != nil {
		if m != nil {
			m.PushError()
		}
		return res, err
	}
	if m != nil {
		m.PushOK(len(res.Receipts))
	}
	return res, nil
}

// ReceiveAck records an endpoint applying a pushed version.
// A repeat ack does not observe the histogram again.
func ReceiveAck(ctx context.Context, ctl policy.Controller, m *metrics.Metrics, tenantID, actor, pushID string, at time.Time) (policy.AckResult, error) {
	res, err := ctl.Ack(ctx, tenantID, actor, pushID, at)
	if err != nil {
		return res, err
	}
	if m != nil && res.First {
		m.Ack(res.Seconds)
	}
	return res, nil
}
