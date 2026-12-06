package redact

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode"
)

// Placeholder replaces a matched secret or PII value.
const Placeholder = "[REDACTED]"

var errTrailing = errors.New("redact: trailing json")

var (
	pemRe        = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----.*?-----END [A-Z0-9 ]{0,40}PRIVATE KEY-----`)
	userinfoRe   = regexp.MustCompile(`(?i)\b([a-z][a-z0-9+.-]*)://([^/\s:@]+):([^/\s@]+)@`)
	bearerRe     = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9\-._~+/]{8,}=*`)
	jwtRe        = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\b`)
	tokenRe      = regexp.MustCompile(`\b(?:(?:AKIA|ASIA)[0-9A-Z]{16}|gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{22,}|glpat-[A-Za-z0-9_\-]{16,}|xox[baprs]-[A-Za-z0-9\-]{10,}|xapp-[A-Za-z0-9\-]{10,}|sk-[A-Za-z0-9_\-]{20,})\b`)
	assignRe     = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|api[_-]?key|access[_-]?token|refresh[_-]?token|client[_-]?secret|aws_secret_access_key|authorization|credential|token)\b(\s*[=:]\s*)(["']?)([^\s"',;&]{4,})`)
	emailRe      = regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`)
	ssnRe        = regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`)
	phoneRe      = regexp.MustCompile(`\b(?:\+1[-. ])?\(?\d{3}\)?[-. ]\d{3}[-. ]\d{4}\b`)
	cardRe       = regexp.MustCompile(`\d(?:[ -]?\d){12,18}`)
	sensitiveKey = regexp.MustCompile(`(?i)^(password|passwd|pwd|secret|api[_-]?key|access[_-]?token|refresh[_-]?token|client[_-]?secret|aws_secret_access_key|authorization|credential|ssn)$`)
)

// Text redacts secrets and PII in s. A string with no match is returned unchanged.
func Text(s string) string {
	if s == "" || s == Placeholder {
		return s
	}
	s = pemRe.ReplaceAllString(s, Placeholder)
	s = userinfoRe.ReplaceAllString(s, "${1}://"+Placeholder+"@")
	s = bearerRe.ReplaceAllString(s, "Bearer "+Placeholder)
	s = jwtRe.ReplaceAllString(s, Placeholder)
	s = tokenRe.ReplaceAllString(s, Placeholder)
	s = assignRe.ReplaceAllString(s, "${1}${2}${3}"+Placeholder)
	s = emailRe.ReplaceAllString(s, Placeholder)
	s = ssnRe.ReplaceAllString(s, Placeholder)
	s = redactCards(s)
	s = phoneRe.ReplaceAllString(s, Placeholder)
	return s
}

// JSON redacts every string in a JSON value. The result is compact JSON.
// An empty input becomes an empty object.
func JSON(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []byte("{}"), nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errTrailing
	}
	return json.Marshal(scrub(v))
}

func scrub(v any) any {
	switch t := v.(type) {
	case string:
		return Text(t)
	case json.Number:
		if redactCards(t.String()) != t.String() {
			return Placeholder
		}
		return t
	case map[string]any:
		for k, val := range t {
			if s, ok := val.(string); ok && s != "" && sensitiveKey.MatchString(k) {
				t[k] = Placeholder
				continue
			}
			if strings.EqualFold(k, "token") {
				if s, ok := val.(string); ok && secretish(s) {
					t[k] = Placeholder
					continue
				}
			}
			t[k] = scrub(val)
		}
		return t
	case []any:
		for i := range t {
			t[i] = scrub(t[i])
		}
		return t
	default:
		return v
	}
}

func secretish(s string) bool {
	if len(s) < 8 {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func redactCards(s string) string {
	return cardRe.ReplaceAllStringFunc(s, func(m string) string {
		digits := digitsOnly(m)
		if len(digits) < 13 || len(digits) > 19 {
			return m
		}
		if luhn(digits) {
			return Placeholder
		}
		return m
	})
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func luhn(digits string) bool {
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}
