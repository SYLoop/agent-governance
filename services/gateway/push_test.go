package gateway

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/yansigit/agent-governance/contracts/policy"
	"github.com/yansigit/agent-governance/services/policy/metrics"
)

type fake struct {
	push func() (policy.PushResult, error)
	ack  func() (policy.AckResult, error)
}

func (f fake) Push(context.Context, string, string, string, time.Time) (policy.PushResult, error) {
	return f.push()
}

func (f fake) Ack(context.Context, string, string, string, time.Time) (policy.AckResult, error) {
	return f.ack()
}

func TestPushCountsNewReceipts(t *testing.T) {
	m := metrics.New()
	ctl := fake{push: func() (policy.PushResult, error) {
		return policy.PushResult{Receipts: []policy.Receipt{{ID: "a"}, {ID: "b"}}, Pending: 2}, nil
	}}
	res, err := Push(context.Background(), ctl, m, "t", "ada", "asg", time.Unix(10, 0))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Receipts) != 2 || m.Pending() != 2 {
		t.Fatalf("receipts=%d pending=%v", len(res.Receipts), m.Pending())
	}
}

func TestPushErrorIncrementsErrorCounter(t *testing.T) {
	m := metrics.New()
	ctl := fake{push: func() (policy.PushResult, error) {
		return policy.PushResult{}, errors.New("down")
	}}
	_, err := Push(context.Background(), ctl, m, "t", "ada", "asg", time.Unix(10, 0))
	if err == nil {
		t.Fatal("expected error")
	}
	if m.Pending() != 0 {
		t.Fatalf("pending = %v", m.Pending())
	}
}

func TestRepeatAckDoesNotObserveTwice(t *testing.T) {
	m := metrics.New()
	m.PushOK(1)
	calls := 0
	ctl := fake{ack: func() (policy.AckResult, error) {
		calls++
		return policy.AckResult{PushID: "p", Seconds: 0.02, First: calls == 1}, nil
	}}
	if _, err := ReceiveAck(context.Background(), ctl, m, "t", "ep", "p", time.Unix(12, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := ReceiveAck(context.Background(), ctl, m, "t", "ep", "p", time.Unix(13, 0)); err != nil {
		t.Fatal(err)
	}
	if m.PropagationSamples() != 1 {
		t.Fatalf("samples = %d", m.PropagationSamples())
	}
	if m.Pending() != 0 {
		t.Fatalf("pending = %v", m.Pending())
	}
}
