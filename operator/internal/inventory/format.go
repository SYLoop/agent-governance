// Package inventory prints the deployment inventory from fleet status.
package inventory

import (
	"fmt"
	"strings"
	"time"
)

// Row is one endpoint: which version it runs, and since when.
type Row struct {
	ID       string
	Hostname string
	Version  string
	Release  string
	Since    time.Time
}

// Format renders rows as a table. The since column is UTC RFC3339.
func Format(rows []Row) string {
	var b strings.Builder
	fmt.Fprintf(&b, "ENDPOINT\tHOSTNAME\tVERSION\tRELEASE\tSINCE\n")
	for _, row := range rows {
		since := ""
		if !row.Since.IsZero() {
			since = row.Since.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\n", row.ID, row.Hostname, row.Version, row.Release, since)
	}
	return b.String()
}
