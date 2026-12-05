package spend

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Rate is the operator-supplied price for one model, in micro-dollars per
// million tokens. It is configuration, not a credential.
type Rate struct {
	Model               string
	InputMicrosPerMTok  int64
	OutputMicrosPerMTok int64
	CacheMicrosPerMTok  int64
}

// Table maps a model id to a rate. An unknown model is unpriced.
type Table struct {
	models map[string]Rate
}

type pricingFile struct {
	Models []pricingRow `json:"models"`
}

type pricingRow struct {
	Model  string `json:"model"`
	Input  string `json:"input_usd_per_mtok"`
	Output string `json:"output_usd_per_mtok"`
	Cache  string `json:"cache_usd_per_mtok"`
}

// ParsePricing reads a pricing table from JSON. An empty model list is valid.
// Decimal prices accept at most six fractional digits.
func ParsePricing(data []byte) (Table, error) {
	var file pricingFile
	if err := json.Unmarshal(data, &file); err != nil {
		return Table{}, fmt.Errorf("%w: pricing json: %v", ErrValidation, err)
	}
	models := make(map[string]Rate, len(file.Models))
	for _, row := range file.Models {
		model := row.Model
		if strings.TrimSpace(model) == "" || strings.TrimSpace(model) != model {
			return Table{}, fmt.Errorf("%w: pricing model is required", ErrValidation)
		}
		if _, exists := models[model]; exists {
			return Table{}, fmt.Errorf("%w: duplicate price for %s", ErrValidation, model)
		}
		if strings.TrimSpace(row.Input) == "" || strings.TrimSpace(row.Output) == "" {
			return Table{}, fmt.Errorf("%w: input and output prices are required for %s", ErrValidation, model)
		}
		in, err := ParseUSDToMicros(row.Input)
		if err != nil {
			return Table{}, fmt.Errorf("input price for %s: %w", model, err)
		}
		out, err := ParseUSDToMicros(row.Output)
		if err != nil {
			return Table{}, fmt.Errorf("output price for %s: %w", model, err)
		}
		var cache int64
		if strings.TrimSpace(row.Cache) != "" {
			cache, err = ParseUSDToMicros(row.Cache)
			if err != nil {
				return Table{}, fmt.Errorf("cache price for %s: %w", model, err)
			}
		}
		models[model] = Rate{
			Model:               model,
			InputMicrosPerMTok:  in,
			OutputMicrosPerMTok: out,
			CacheMicrosPerMTok:  cache,
		}
	}
	return Table{models: models}, nil
}

// Quote returns the micro-dollar cost of a token triple. ok is false when
// the model is absent. Fractional micros are truncated toward zero.
func (t Table) Quote(model string, input, output, cache int64) (micros int64, ok bool, err error) {
	if input < 0 || output < 0 || cache < 0 {
		return 0, false, fmt.Errorf("%w: negative tokens", ErrValidation)
	}
	rate, found := t.models[model]
	if !found {
		return 0, false, nil
	}
	parts := []struct {
		tokens int64
		rate   int64
	}{
		{input, rate.InputMicrosPerMTok},
		{output, rate.OutputMicrosPerMTok},
		{cache, rate.CacheMicrosPerMTok},
	}
	var sum int64
	for _, part := range parts {
		portion, err := mulDiv(part.tokens, part.rate, 1_000_000)
		if err != nil {
			return 0, true, err
		}
		sum, err = addInt(sum, portion)
		if err != nil {
			return 0, true, err
		}
	}
	return sum, true, nil
}
