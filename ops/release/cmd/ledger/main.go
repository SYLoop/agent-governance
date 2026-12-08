package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/yansigit/agent-governance/ops/release"
)

func main() {
	ledger := flag.String("ledger", "ops/release/ledger.json", "ledger path")
	changelog := flag.String("changelog", "", "write the changelog here, or - for stdout")
	gatesPath := flag.String("gates", "", "JSON file of gate results; required when appending")
	version := flag.String("version", "", "release version")
	from := flag.String("from", "", "first commit in the range")
	to := flag.String("to", "", "last commit in the range")
	at := flag.String("at", "", "RFC3339 record time; default is the current UTC time")
	printOnly := flag.Bool("print", false, "print the changelog for the existing ledger and do not append")
	flag.Parse()

	if *printOnly {
		records, err := release.Load(*ledger)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ledger: %v\n", err)
			os.Exit(1)
		}
		fmt.Print(release.Changelog(records))
		return
	}
	if *version == "" || *from == "" || *to == "" || *gatesPath == "" {
		fmt.Fprintln(os.Stderr, "-version, -from, -to, and -gates are required")
		os.Exit(2)
	}
	raw, err := os.ReadFile(*gatesPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gates: %v\n", err)
		os.Exit(1)
	}
	var gates []release.Gate
	if err := json.Unmarshal(raw, &gates); err != nil {
		fmt.Fprintf(os.Stderr, "gates: %v\n", err)
		os.Exit(1)
	}
	recorded := time.Now().UTC().Format(time.RFC3339)
	if *at != "" {
		recorded = *at
	}
	rec := release.Record{
		Version:    *version,
		From:       *from,
		To:         *to,
		Gates:      gates,
		RecordedAt: recorded,
	}
	if err := release.Append(*ledger, rec); err != nil {
		fmt.Fprintf(os.Stderr, "append: %v\n", err)
		os.Exit(1)
	}
	records, err := release.Load(*ledger)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ledger: %v\n", err)
		os.Exit(1)
	}
	text := release.Changelog(records)
	if *changelog == "-" || *changelog == "" {
		fmt.Print(text)
		return
	}
	if err := os.WriteFile(*changelog, []byte(text), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "changelog: %v\n", err)
		os.Exit(1)
	}
}
