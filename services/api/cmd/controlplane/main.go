package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/SYProds/agent-governance/auth"
	"github.com/yansigit/agent-governance/observability"
	"github.com/yansigit/agent-governance/services/api"
	"github.com/yansigit/agent-governance/services/messaging"
	"github.com/yansigit/agent-governance/services/policy/metrics"
	"github.com/yansigit/agent-governance/services/spend"
	"github.com/yansigit/agent-governance/services/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(runHealthcheck())
	}
	admin := os.Getenv("GOVERNANCE_ADMIN_DATABASE_URL")
	appDSN := os.Getenv("GOVERNANCE_APP_DATABASE_URL")
	role := os.Getenv("GOVERNANCE_APP_ROLE")
	if role == "" {
		role = "governance_app"
	}
	if admin == "" || appDSN == "" {
		log.Fatal("GOVERNANCE_ADMIN_DATABASE_URL and GOVERNANCE_APP_DATABASE_URL are required")
	}
	ctx := context.Background()
	shutdown, err := observability.Install(ctx, "api")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = shutdown(context.Background()) }()
	if err := store.Migrate(ctx, admin, role); err != nil {
		log.Fatal(err)
	}
	db, err := store.Open(ctx, appDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	addr := os.Getenv("GOVERNANCE_HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	table, err := loadPricing()
	if err != nil {
		log.Fatal(err)
	}
	ledger, err := spend.New(table, spend.WriterEmitter{Writer: db})
	if err != nil {
		log.Fatal(err)
	}
	apiSrv := api.NewServer(db, metrics.New())
	apiSrv.CAFile = os.Getenv("GATEWAY_CA_FILE")
	apiSrv.Spend = spend.Handler(ledger)
	if iss := os.Getenv("AUTH_ISSUER"); iss != "" {
		v, err := auth.NewVerifier(auth.Config{Issuer: iss, Audience: os.Getenv("AUTH_AUDIENCE"), JWKSURL: os.Getenv("AUTH_JWKS_URL")})
		if err != nil {
			log.Fatal(err)
		}
		apiSrv.Verifier = v
		apiSrv.AllowLegacyHeaders = os.Getenv("GOVERNANCE_AUTH_ALLOW_LEGACY") == "true"
		log.Printf("bearer auth on (issuer %s), legacy headers allowed: %v", iss, apiSrv.AllowLegacyHeaders)
	}
	if backend := strings.TrimSpace(os.Getenv("GOVERNANCE_MESSAGING_BACKEND")); backend != "" {
		bus, err := messaging.Open(ctx, messaging.Config{
			Backend: backend,
			NATS:    messaging.NATSConfig{URL: os.Getenv("GOVERNANCE_NATS_URL")},
			AWS: messaging.AWSConfig{
				AuditTopicARN: os.Getenv("GOVERNANCE_SNS_AUDIT_TOPIC_ARN"),
				AlertTopicARN: os.Getenv("GOVERNANCE_SNS_ALERT_TOPIC_ARN"),
				AuditQueueURL: os.Getenv("GOVERNANCE_SQS_AUDIT_QUEUE_URL"),
				AlertQueueURL: os.Getenv("GOVERNANCE_SQS_ALERT_QUEUE_URL"),
			},
		})
		if err != nil {
			log.Fatal(err)
		}
		defer func() { _ = bus.Close() }()
		apiSrv.Events = bus
	}
	srv := &http.Server{
		Addr:              addr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("control plane listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func loadPricing() (spend.Table, error) {
	path := strings.TrimSpace(os.Getenv("GOVERNANCE_PRICING_FILE"))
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
	addr := os.Getenv("GOVERNANCE_HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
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
	if strings.TrimSpace(port) == "" {
		return 1
	}
	return 0
}
