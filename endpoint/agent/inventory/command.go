package inventory

import (
	"net/url"
	"strings"
)

// FormatCommand is the canonical stdio identity: the executable followed by
// its arguments. Arguments that are empty or contain spaces or quotes are
// quoted. This string is what command_or_url carries for a stdio server.
func FormatCommand(command string, args []string) string {
	parts := make([]string, 0, 1+len(args))
	if command != "" {
		parts = append(parts, quoteArg(command))
	}
	for _, arg := range args {
		parts = append(parts, quoteArg(arg))
	}
	return strings.Join(parts, " ")
}

func quoteArg(s string) string {
	if s == "" || strings.ContainsAny(s, " \t\"\\") {
		escaped := strings.ReplaceAll(s, `\`, `\\`)
		escaped = strings.ReplaceAll(escaped, `"`, `\"`)
		return `"` + escaped + `"`
	}
	return s
}

// SanitizeURL strips userinfo, query, and fragment from an MCP endpoint.
// Those parts are where tokens show up. The scheme, host, and path stay.
// A value that is not an absolute URL has its query and fragment cut off.
func SanitizeURL(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		if i := strings.IndexAny(raw, "?#"); i >= 0 {
			return raw[:i]
		}
		return raw
	}
	parsed.User = nil
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String()
}
