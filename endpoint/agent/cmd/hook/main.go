// Command governance-hook is the pre-execution hook binary.
//
// With no arguments it reads one harness payload on stdin and writes the
// allow or deny decision on stdout. It does not run the tool command.
//
//	governance-hook decide --id HOLD --decision approve --approver USER
//
// writes the decision the waiting hook polls for.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/yansigit/agent-governance/endpoint/agent/enforce"
	"github.com/yansigit/agent-governance/observability"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "decide" {
		os.Exit(runDecide(os.Args[2:]))
	}
	os.Exit(runHook())
}

func runDecide(args []string) int {
	fs := flag.NewFlagSet("decide", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dir := fs.String("dir", os.Getenv("GOVERNANCE_HOLDS"), "hold directory")
	id := fs.String("id", "", "hold id")
	decision := fs.String("decision", "", "approve or deny")
	approver := fs.String("approver", "", "approver id")
	note := fs.String("note", "", "optional note")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	err := enforce.FileHolds{Dir: *dir}.Decide(enforce.Approval{
		Decision: *decision,
		Approver: *approver,
		Note:     *note,
	}, *id)
	if err != nil {
		fmt.Fprintf(os.Stderr, "decide: %v\n", err)
		return 2
	}
	return 0
}

func runHook() int {
	if shutdown, err := observability.Install(context.Background(), "endpoint"); err == nil {
		defer func() { _ = shutdown(context.Background()) }()
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 1<<20))
	if err != nil {
		return writeDeny("", "", "hook input could not be read")
	}
	proposal, err := enforce.Parse(raw)
	if err != nil {
		family := os.Getenv("GOVERNANCE_HARNESS")
		return writeDeny(family, "", "hook payload was rejected")
	}
	if proposal.Family == "" {
		proposal.Family = os.Getenv("GOVERNANCE_HARNESS")
	}
	engine, family, event, setupErr := engineFromEnv()
	if proposal.Family == "" {
		proposal.Family = family
	}
	eventName := proposal.Event
	if eventName == "" {
		eventName = event
	}
	if setupErr != nil {
		return writeDeny(proposal.Family, eventName, "hook is not configured")
	}
	out, err := engine.Enforce(context.Background(), proposal)
	if err != nil && out.Final != "allow" {
		if out.Reason == "" {
			out.Reason = "denied"
		}
		return writeDeny(proposal.Family, eventName, out.Reason)
	}
	if out.Final != "allow" {
		out.Final = "deny"
	}
	return writeDecision(proposal.Family, eventName, out.Final, out.Reason)
}

func engineFromEnv() (*enforce.Engine, string, string, error) {
	policyPath := os.Getenv("GOVERNANCE_POLICY")
	auditPath := os.Getenv("GOVERNANCE_AUDIT")
	holds := os.Getenv("GOVERNANCE_HOLDS")
	tenant := os.Getenv("GOVERNANCE_TENANT")
	if policyPath == "" || auditPath == "" || holds == "" || tenant == "" {
		return nil, os.Getenv("GOVERNANCE_HARNESS"), "", fmt.Errorf("missing hook configuration")
	}
	timeout := 2 * time.Minute
	if raw := os.Getenv("GOVERNANCE_HOLD_TIMEOUT"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return nil, "", "", err
		}
		timeout = d
	}
	var budget enforce.BudgetDecider
	if url := os.Getenv("GOVERNANCE_SPEND_URL"); url != "" {
		// A hung spend service must not outlive the harness hook timeout.
		// An error here fails closed inside Enforce.
		budget = enforce.HTTPBudget{Endpoint: url, Client: &http.Client{Timeout: 2 * time.Second}}
	}
	actor := os.Getenv("GOVERNANCE_ACTOR")
	if actor == "" {
		actor = "endpoint-hook"
	}
	var kill enforce.KillSwitch
	if path := os.Getenv("GOVERNANCE_KILL_FILE"); path != "" {
		kill = enforce.FileKill{Path: path}
	}
	return &enforce.Engine{
		Policy:   enforce.FilePolicy{Path: policyPath},
		Budget:   budget,
		Holds:    enforce.FileHolds{Dir: holds},
		Kill:     kill,
		Audit:    &enforce.ChainFile{Path: auditPath},
		TenantID: tenant,
		Actor:    actor,
		Timeout:  timeout,
	}, os.Getenv("GOVERNANCE_HARNESS"), "", nil
}

func writeDeny(family, event, reason string) int {
	return writeDecision(family, event, "deny", reason)
}

func writeDecision(family, event, final, reason string) int {
	body, err := enforce.Render(family, event, final, reason)
	if err != nil {
		fmt.Fprintf(os.Stderr, "hook render: %v\n", err)
		return 2
	}
	if _, err := os.Stdout.Write(append(body, '\n')); err != nil {
		return 2
	}
	return 0
}
