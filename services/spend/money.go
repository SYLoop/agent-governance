package spend

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParseUSDToMicros parses a non-negative USD decimal into micro-dollars.
// At most six fractional digits are accepted. Values smaller than one
// micro-dollar cannot be represented.
func ParseUSDToMicros(s string) (int64, error) {
	return parseScaled(s, 6)
}

// FormatUSD renders micro-dollars as a fixed six-digit USD decimal.
func FormatUSD(micros int64) string {
	sign := ""
	if micros < 0 {
		sign = "-"
		micros = -micros
	}
	return fmt.Sprintf("%s%d.%06d", sign, micros/1_000_000, micros%1_000_000)
}

// parsePercentToBPS parses a percent with at most two fractional digits into
// basis points of a percent, where 8000 is 80.00% and 10000 is 100%.
func parsePercentToBPS(s string) (int64, error) {
	return parseScaled(s, 2)
}

func formatPercent(bps int64) string {
	whole := bps / 100
	frac := bps % 100
	if frac == 0 {
		return strconv.FormatInt(whole, 10)
	}
	if frac%10 == 0 {
		return fmt.Sprintf("%d.%d", whole, frac/10)
	}
	return fmt.Sprintf("%d.%02d", whole, frac)
}

func parseScaled(s string, fracDigits int) (int64, error) {
	if s == "" || strings.ContainsAny(s, "eE+ \t") {
		return 0, fmt.Errorf("%w: invalid decimal %q", ErrValidation, s)
	}
	whole, frac, dotted := strings.Cut(s, ".")
	if whole == "" || !digits(whole) || (len(whole) > 1 && whole[0] == '0') {
		return 0, fmt.Errorf("%w: invalid decimal %q", ErrValidation, s)
	}
	if dotted {
		if frac == "" || len(frac) > fracDigits || !digits(frac) {
			return 0, fmt.Errorf("%w: invalid decimal %q", ErrValidation, s)
		}
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid decimal %q", ErrValidation, s)
	}
	scale := int64(1)
	for i := 0; i < fracDigits; i++ {
		scale *= 10
	}
	if frac == "" {
		if w > math.MaxInt64/scale {
			return 0, fmt.Errorf("%w: decimal overflow", ErrValidation)
		}
		return w * scale, nil
	}
	padded := frac + strings.Repeat("0", fracDigits-len(frac))
	f, err := strconv.ParseInt(padded, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid decimal %q", ErrValidation, s)
	}
	if w > (math.MaxInt64-f)/scale {
		return 0, fmt.Errorf("%w: decimal overflow", ErrValidation)
	}
	return w*scale + f, nil
}

func digits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func mulDiv(tokens, rate, divisor int64) (int64, error) {
	if tokens == 0 || rate == 0 {
		return 0, nil
	}
	if tokens < 0 || rate < 0 || divisor <= 0 {
		return 0, fmt.Errorf("%w: negative cost factor", ErrValidation)
	}
	if tokens > math.MaxInt64/rate {
		return 0, fmt.Errorf("%w: cost overflow", ErrValidation)
	}
	return tokens * rate / divisor, nil
}

func addInt(a, b int64) (int64, error) {
	if b > 0 && a > math.MaxInt64-b {
		return 0, fmt.Errorf("%w: cost overflow", ErrValidation)
	}
	return a + b, nil
}

// reachedWarn reports whether spend/cap is at or above warnBPS/10000.
func reachedWarn(spendMicros, capMicros, warnBPS int64) bool {
	if spendMicros <= 0 || capMicros <= 0 || warnBPS <= 0 {
		return false
	}
	if spendMicros > math.MaxInt64/10000 || (warnBPS > 0 && capMicros > math.MaxInt64/warnBPS) {
		return spendMicros >= capMicros
	}
	return spendMicros*10000 >= capMicros*warnBPS
}

func formatRatio(spendMicros, capMicros int64) string {
	if capMicros <= 0 || spendMicros <= 0 {
		return "0.000000"
	}
	if spendMicros > math.MaxInt64/1_000_000 {
		return FormatUSD(spendMicros)
	}
	scaled := spendMicros * 1_000_000 / capMicros
	return fmt.Sprintf("%d.%06d", scaled/1_000_000, scaled%1_000_000)
}
