package spend_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yansigit/agent-governance/services/spend"
)

func TestParsePricingExampleHasNoSecrets(t *testing.T) {
	path := filepath.Join("pricing.example.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, needle := range []string{"sk-", "api_key", "BEGIN ", "password", "secret"} {
		if strings.Contains(strings.ToLower(text), strings.ToLower(needle)) {
			t.Fatalf("example pricing contains %q", needle)
		}
	}
	table, err := spend.ParsePricing(raw)
	if err != nil {
		t.Fatal(err)
	}
	micros, ok, err := table.Quote("example-fast", 1_000_000, 0, 0)
	if err != nil || !ok {
		t.Fatalf("quote example-fast: ok=%v err=%v", ok, err)
	}
	if micros != 1_000_000 {
		t.Fatalf("1M input tokens at $1/MTok = %d micros, want 1000000", micros)
	}
}

func TestQuoteExactAndTruncation(t *testing.T) {
	table, err := spend.ParsePricing([]byte(`{
	  "models": [{
	    "model": "example-fast",
	    "input_usd_per_mtok": "1.00",
	    "output_usd_per_mtok": "2",
	    "cache_usd_per_mtok": "0.10"
	  }]
	}`))
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := table.Quote("example-fast", 1000, 1000, 1000)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	// 1000*1 + 1000*2 + 1000*0.10 micros-per-token, in micros:
	// input 1000 * 1_000_000 / 1e6 = 1000
	// output 1000 * 2_000_000 / 1e6 = 2000
	// cache 1000 * 100_000 / 1e6 = 100
	if got != 3100 {
		t.Fatalf("cost micros = %d, want 3100", got)
	}
	partial, ok, err := table.Quote("example-fast", 0, 0, 1)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if partial != 0 {
		t.Fatalf("1 cache token at $0.10/MTok = %d micros, want 0 (sub-micro truncation)", partial)
	}
	_, ok, err = table.Quote("missing-model", 1, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("unknown model was priced")
	}
}

func TestParsePricingRejects(t *testing.T) {
	cases := map[string]string{
		"duplicate": `{"models":[
			{"model":"m","input_usd_per_mtok":"1","output_usd_per_mtok":"1"},
			{"model":"m","input_usd_per_mtok":"2","output_usd_per_mtok":"2"}]}`,
		"blank model":   `{"models":[{"model":" ","input_usd_per_mtok":"1","output_usd_per_mtok":"1"}]}`,
		"bad decimal":   `{"models":[{"model":"m","input_usd_per_mtok":"1.0000001","output_usd_per_mtok":"1"}]}`,
		"negative":      `{"models":[{"model":"m","input_usd_per_mtok":"-1","output_usd_per_mtok":"1"}]}`,
		"exponent":      `{"models":[{"model":"m","input_usd_per_mtok":"1e-2","output_usd_per_mtok":"1"}]}`,
		"missing input": `{"models":[{"model":"m","output_usd_per_mtok":"1"}]}`,
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := spend.ParsePricing([]byte(raw)); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	if _, err := spend.ParseUSDToMicros("0.000001"); err != nil {
		t.Fatal(err)
	}
	if _, err := spend.ParseUSDToMicros("1."); err == nil {
		t.Fatal("expected trailing-dot error")
	}
}
