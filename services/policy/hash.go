package policy

import "regexp"

// hashRe is the SHA-256 hex digest inventory uses for a tool list.
var hashRe = regexp.MustCompile(`(?i)^[0-9a-f]{64}$`)
