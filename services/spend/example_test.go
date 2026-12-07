package spend_test

import (
	"testing"

	"github.com/yansigit/agent-governance/services/spend"
)

func TestExamplePricingQuotesTheSampleModel(t *testing.T) {
	table, err := spend.ExamplePricing()
	if err != nil {
		t.Fatal(err)
	}
	micros, ok, err := table.Quote("example-fast", 1_000_000, 0, 0)
	if err != nil || !ok {
		t.Fatalf("quote ok=%v err=%v", ok, err)
	}
	if micros != 1_000_000 {
		t.Fatalf("micros %d", micros)
	}
}
