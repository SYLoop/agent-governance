package spend

import _ "embed"

//go:embed pricing.example.json
var examplePricing []byte

// ExamplePricing is the illustrative table embedded in the control-plane
// binary. The rates are examples, not a provider's current prices.
func ExamplePricing() (Table, error) {
	return ParsePricing(examplePricing)
}
