package spend

import (
	"time"

	"github.com/SYProds/agent-governance/federation/subgraph"
)

// Resolver adapts the spend service's rollup API. It owns no data.
type Resolver struct {
	Rollups subgraph.Upstream
	Now     func() time.Time
}

// rollupRow is services/spend.RollupRow on the wire.
type rollupRow struct {
	Key             string `json:"key"`
	InputTokens     int64  `json:"input_tokens"`
	OutputTokens    int64  `json:"output_tokens"`
	CacheTokens     int64  `json:"cache_tokens"`
	CostUSD         string `json:"cost_usd"`
	APIKeyEvents    int64  `json:"api_key_events"`
	UnmeteredEvents int64  `json:"unmetered_events"`
}
