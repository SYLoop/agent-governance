package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/yansigit/agent-governance/services/gateway"
	"github.com/yansigit/agent-governance/services/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(runHealthcheck())
	}
	if err := serve(); err != nil {
		log.Fatal(err)
	}
}

func serve() error {
	dsn := os.Getenv("GOVERNANCE_APP_DATABASE_URL")
	if dsn == "" {
		return errors.New("GOVERNANCE_APP_DATABASE_URL is required")
	}
	dir := stateDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	ctx := context.Background()
	db, err := store.Open(ctx, dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	now := time.Now().UTC()
	ca, err := gateway.LoadOrCreateAuthority(dir, now)
	if err != nil {
		return err
	}
	names := splitList(os.Getenv("GATEWAY_DNS_NAMES"))
	if len(names) == 0 {
		names = []string{"localhost", "gateway"}
	}
	ips := []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}
	for _, raw := range splitList(os.Getenv("GATEWAY_IP_SANS")) {
		if ip := net.ParseIP(raw); ip != nil {
			ips = append(ips, ip)
		}
	}
	cert, err := ca.ServerCertificate(dir, names, ips, now)
	if err != nil {
		return err
	}
	addr := os.Getenv("GATEWAY_ADDR")
	if addr == "" {
		addr = ":8443"
	}
	ln, err := gateway.Listen(addr, cert, ca.Cert)
	if err != nil {
		return err
	}
	ttl := gateway.DefaultCertTTL
	if raw := os.Getenv("GATEWAY_CERT_TTL"); raw != "" {
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			return err
		}
		ttl = parsed
	}
	channel := &gateway.Channel{CA: ca, DB: db, CertTTL: ttl}
	srv := &http.Server{Handler: channel.Handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("gateway listening on %s ca %s", addr, ca.Fingerprint())
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func runHealthcheck() int {
	port := "8443"
	if addr := os.Getenv("GATEWAY_ADDR"); addr != "" {
		_, parsed, err := net.SplitHostPort(addr)
		if err != nil && strings.HasPrefix(addr, ":") {
			parsed = strings.TrimPrefix(addr, ":")
			err = nil
		}
		if err != nil || parsed == "" {
			log.Printf("healthcheck addr: %v", err)
			return 1
		}
		port = parsed
	}
	pemBytes, err := os.ReadFile(stateDir() + "/ca.crt")
	if err != nil {
		log.Printf("healthcheck ca: %v", err)
		return 1
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		log.Printf("healthcheck ca pem")
		return 1
	}
	client := &http.Client{
		Timeout: 2 * time.Second,
		Transport: &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs:    pool,
			MinVersion: tls.VersionTLS12,
		}},
	}
	resp, err := client.Get("https://127.0.0.1:" + port + "/healthz")
	if err != nil {
		log.Printf("healthcheck: %v", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		log.Printf("healthcheck status %d", resp.StatusCode)
		return 1
	}
	return 0
}

func stateDir() string {
	if dir := os.Getenv("GATEWAY_STATE_DIR"); dir != "" {
		return dir
	}
	return "/var/lib/agent-governance"
}

func splitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
