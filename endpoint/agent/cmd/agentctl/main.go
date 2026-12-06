package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "stop" {
		fmt.Fprintln(os.Stderr, "usage: agentctl stop [--addr URL] [--addr-file PATH] [--scope endpoint|session|tenant] [--session ID]")
		os.Exit(2)
	}
	fs := flag.NewFlagSet("stop", flag.ExitOnError)
	addr := fs.String("addr", "", "endpoint agent base URL")
	addrFile := fs.String("addr-file", "", "file written by the endpoint agent")
	scope := fs.String("scope", "endpoint", "tenant, endpoint, or session")
	session := fs.String("session", "", "session id when scope is session")
	if err := fs.Parse(os.Args[2:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	base := strings.TrimRight(strings.TrimSpace(*addr), "/")
	if base == "" && *addrFile != "" {
		raw, err := os.ReadFile(*addrFile)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		base = strings.TrimSpace(string(raw))
	}
	if base == "" {
		fmt.Fprintln(os.Stderr, "addr or addr-file is required")
		os.Exit(2)
	}
	body, err := json.Marshal(map[string]string{"scope": *scope, "session_id": *session})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/stop", bytes.NewReader(body))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer func() { _ = res.Body.Close() }()
	got, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode >= 300 {
		fmt.Fprintf(os.Stderr, "stop failed: %s\n", bytes.TrimSpace(got))
		os.Exit(1)
	}
	fmt.Printf("%s", got)
}
