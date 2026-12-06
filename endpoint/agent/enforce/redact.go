package enforce

import "strings"

// Redact shortens a command and masks token-shaped values before it is
// written to the audit log or a hold file. The policy decision uses the
// original text; only the record is redacted.
func Redact(command string) string {
	if command == "" {
		return ""
	}
	out := maskAssignments(command)
	const max = 400
	if len(out) > max {
		return out[:max] + "…"
	}
	return out
}

func maskAssignments(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if n, ok := maskAt(s, i); ok {
			b.WriteString("[redacted]")
			i += n
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func maskAt(s string, i int) (int, bool) {
	rest := s[i:]
	if strings.HasPrefix(rest, "AKIA") && len(rest) >= 20 && allUpperNum(rest[4:20]) {
		return 20, true
	}
	low := strings.ToLower(rest)
	for _, prefix := range []string{"bearer ", "ghp_", "sk-"} {
		if strings.HasPrefix(low, prefix) && prefix != "bearer " {
			n := prefixLen(rest, len(prefix))
			if n > len(prefix) {
				return n, true
			}
		}
		if prefix == "bearer " && strings.HasPrefix(low, "bearer ") {
			n := 7
			n += skipSpace(rest[n:])
			tok := tokenLen(rest[n:])
			if tok > 0 {
				return n + tok, true
			}
		}
	}
	for _, key := range []string{"api_key", "api-key", "apikey", "secret", "token", "password", "passwd"} {
		if len(low) < len(key) || low[:len(key)] != key {
			continue
		}
		j := len(key)
		j += skipSpace(rest[j:])
		if j >= len(rest) || (rest[j] != '=' && rest[j] != ':') {
			continue
		}
		j++
		j += skipSpace(rest[j:])
		tok := tokenLen(rest[j:])
		if tok == 0 {
			continue
		}
		return j + tok, true
	}
	return 0, false
}

func prefixLen(s string, start int) int {
	return start + tokenLen(s[start:])
}

func tokenLen(s string) int {
	n := 0
	for n < len(s) {
		c := s[n]
		if c == ' ' || c == '\t' || c == '\n' || c == '"' || c == '\'' {
			break
		}
		n++
	}
	return n
}

func skipSpace(s string) int {
	n := 0
	for n < len(s) && (s[n] == ' ' || s[n] == '\t') {
		n++
	}
	return n
}

func allUpperNum(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}
