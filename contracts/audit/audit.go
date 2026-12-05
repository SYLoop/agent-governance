package audit

import (
	"context"
	"time"
)

// Writer appends one JSON payload to a tenant's audit chain.
// payload is a JSON object. Implementations hash it into the chain.
type Writer interface {
	Append(ctx context.Context, tenantID, actor, action, target string, payload []byte, at time.Time) error
}
