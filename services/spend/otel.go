package spend

import (
	"context"
	"math"
	"strconv"

	"github.com/yansigit/agent-governance/observability"
)

func recordSpend(ctx context.Context, got IngestResult) {
	if !got.Priced || got.Duplicate {
		return
	}
	usd, err := strconv.ParseFloat(got.CostUSD, 64)
	if err != nil || math.IsNaN(usd) || math.IsInf(usd, 0) || usd <= 0 {
		return
	}
	observability.RecordSpendUSD(ctx, usd)
}
