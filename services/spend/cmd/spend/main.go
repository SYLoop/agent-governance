package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/yansigit/agent-governance/observability"
	"github.com/yansigit/agent-governance/services/spend"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(runHealthcheck())
	}
	shutdown, err := observability.Install(context.Background(), "spend")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = shutdown(context.Background()) }()
	table, err := loadPricing()
	if err != nil {
		log.Fatal(err)
	}
	svc, err := spend.New(table, spend.NopEmitter{})
	if err != nil {
		log.Fatal(err)
	}
	addr := os.Getenv("SPEND_HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           spend.Handler(svc),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("spend listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func loadPricing() (spend.Table, error) {
	path := os.Getenv("SPEND_PRICING_FILE")
	if path == "" {
		return spend.ExamplePricing()
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return spend.Table{}, err
	}
	return spend.ParsePricing(raw)
}

func runHealthcheck() int {
	addr := os.Getenv("SPEND_HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8081"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		log.Printf("healthcheck addr: %v", err)
		return 1
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	resp, err := http.Get("http://" + net.JoinHostPort(host, port) + "/healthz")
	if err != nil {
		log.Printf("healthcheck: %v", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		log.Printf("healthcheck status %d", resp.StatusCode)
		return 1
	}
	return 0
}
