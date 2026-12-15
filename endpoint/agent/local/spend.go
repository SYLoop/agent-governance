package local

import (
	"context"
	"time"

	"github.com/SYProds/agent-governance/endpoint/agent/enforce"
	"github.com/SYProds/agent-governance/services/policy"
)

// SpendCheck holds tool calls once a configured budget is used up.
// Phase 1 item 6 fills it in; until then it never decides.
type SpendCheck struct {
	Home    Home
	Harness string
	Now     func() time.Time
}

func (c *SpendCheck) Name() string { return "spend" }

func (c *SpendCheck) Check(context.Context, enforce.Proposal) (policy.Effect, string, error) {
	return "", "", nil
}
