package inventory

import (
	"strings"
	"testing"
	"time"
)

func TestFormatAnswersVersionSince(t *testing.T) {
	text := Format([]Row{{
		ID: "rig-01", Hostname: "rig-01", Version: "1.1.0", Release: "6b.1",
		Since: time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC),
	}})
	for _, part := range []string{"ENDPOINT", "rig-01", "1.1.0", "6b.1", "2026-12-08T01:00:00Z"} {
		if !strings.Contains(text, part) {
			t.Fatalf("missing %s in %q", part, text)
		}
	}
}
