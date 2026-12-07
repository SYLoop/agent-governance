package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/yansigit/agent-governance/testrig"
)

type plane struct {
	Control    testrig.Control
	TenantID   string
	EndpointID string
	procs      []*exec.Cmd
}

func (p *plane) Close() {
	for _, cmd := range p.procs {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_, _ = cmd.Process.Wait()
		}
	}
}

func bootPlane(ctx context.Context, cpBin, gwBin, endpointBin, outDir string) (*plane, error) {
	admin := os.Getenv("GOVERNANCE_TEST_DATABASE_URL")
	if admin == "" {
		admin = os.Getenv("GOVERNANCE_ADMIN_DATABASE_URL")
	}
	if admin == "" {
		return nil, fmt.Errorf("GOVERNANCE_TEST_DATABASE_URL is required")
	}
	appDSN, err := ensureAppRole(ctx, admin)
	if err != nil {
		return nil, err
	}
	apiAddr, err := freeAddr()
	if err != nil {
		return nil, err
	}
	gwAddr, err := freeAddr()
	if err != nil {
		return nil, err
	}
	state := filepath.Join(outDir, "gateway")
	if err := os.MkdirAll(state, 0o700); err != nil {
		return nil, err
	}
	apiLog := filepath.Join(outDir, "controlplane.log")
	gwLog := filepath.Join(outDir, "gateway.log")
	apiProc, err := startLogged(cpBin, apiLog, []string{
		"GOVERNANCE_ADMIN_DATABASE_URL=" + admin,
		"GOVERNANCE_APP_DATABASE_URL=" + appDSN,
		"GOVERNANCE_APP_ROLE=governance_app",
		"GOVERNANCE_HTTP_ADDR=" + apiAddr,
	})
	if err != nil {
		return nil, err
	}
	p := &plane{procs: []*exec.Cmd{apiProc}}
	apiURL := "http://" + apiAddr
	if err := waitStatus(ctx, apiURL+"/healthz", nil); err != nil {
		p.Close()
		return nil, fmt.Errorf("control plane: %w", err)
	}
	gwProc, err := startLogged(gwBin, gwLog, []string{
		"GOVERNANCE_APP_DATABASE_URL=" + appDSN,
		"GATEWAY_ADDR=" + gwAddr,
		"GATEWAY_STATE_DIR=" + state,
		"GATEWAY_DNS_NAMES=localhost",
	})
	if err != nil {
		p.Close()
		return nil, err
	}
	p.procs = append(p.procs, gwProc)
	caPath := filepath.Join(state, "ca.crt")
	if err := waitFile(ctx, caPath); err != nil {
		p.Close()
		return nil, err
	}
	pool, err := caPool(caPath)
	if err != nil {
		p.Close()
		return nil, err
	}
	gwURL := "https://" + gwAddr
	if err := waitStatus(ctx, gwURL+"/healthz", pool); err != nil {
		p.Close()
		return nil, fmt.Errorf("gateway: %w", err)
	}
	client := &http.Client{Timeout: 15 * time.Second}
	var tenant struct {
		ID string `json:"id"`
	}
	if err := apiJSON(ctx, client, apiURL, http.MethodPost, "/v1/tenants", "", map[string]any{
		"name": "live-rig", "plan": "oss",
	}, &tenant); err != nil {
		p.Close()
		return nil, err
	}
	var created struct {
		Policy struct {
			ID string `json:"id"`
		} `json:"policy"`
	}
	if err := apiJSON(ctx, client, apiURL, http.MethodPost, "/v1/tenants/"+tenant.ID+"/policies", tenant.ID, map[string]any{
		"name": "live-rig", "default": "deny",
		"mcp": map[string]any{
			"unknown_mode": "deny",
			"servers":      []map[string]string{{"package": "@allowed/mcp"}},
		},
	}, &created); err != nil {
		p.Close()
		return nil, err
	}
	var token struct {
		Token string `json:"token"`
	}
	if err := apiJSON(ctx, client, apiURL, http.MethodPost, "/v1/tenants/"+tenant.ID+"/enrolment-tokens", tenant.ID, map[string]any{
		"ttl_seconds": 900,
	}, &token); err != nil {
		p.Close()
		return nil, err
	}
	enrolDir := filepath.Join(outDir, "endpoint")
	cmd := exec.CommandContext(ctx, endpointBin, "enrol", "--url", gwURL, "--token", token.Token, "--ca-file", caPath, "--state-dir", enrolDir)
	out, err := cmd.CombinedOutput()
	if err != nil {
		p.Close()
		return nil, fmt.Errorf("enrol: %w\n%s", err, out)
	}
	var enrolled struct {
		EndpointID string `json:"endpoint_id"`
	}
	raw, err := os.ReadFile(filepath.Join(enrolDir, "endpoint.json"))
	if err != nil {
		p.Close()
		return nil, err
	}
	if err := json.Unmarshal(raw, &enrolled); err != nil || enrolled.EndpointID == "" {
		p.Close()
		return nil, fmt.Errorf("enrolment state: %v", err)
	}
	p.TenantID = tenant.ID
	p.EndpointID = enrolled.EndpointID
	p.Control = testrig.Control{
		Base: apiURL, Tenant: tenant.ID, PolicyID: created.Policy.ID, Actor: "live-rig", Client: client,
	}
	return p, nil
}

func ensureAppRole(ctx context.Context, adminDSN string) (string, error) {
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return "", err
	}
	defer func() { _ = conn.Close(ctx) }()
	_, err = conn.Exec(ctx, `
		DO $$
		BEGIN
			IF NOT EXISTS (SELECT FROM pg_roles WHERE rolname = 'governance_app') THEN
				CREATE ROLE governance_app LOGIN PASSWORD 'governance_app'
					NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
			END IF;
		END $$`)
	if err != nil {
		return "", err
	}
	if _, err := conn.Exec(ctx, `
		ALTER ROLE governance_app WITH NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE
			LOGIN PASSWORD 'governance_app'`); err != nil {
		return "", err
	}
	u, err := url.Parse(adminDSN)
	if err != nil {
		return "", err
	}
	u.User = url.UserPassword("governance_app", "governance_app")
	return u.String(), nil
}

func startKillAgent(bin string, p *plane, outDir string) (string, *exec.Cmd, error) {
	state := filepath.Join(outDir, "agent-state")
	if err := os.MkdirAll(state, 0o700); err != nil {
		return "", nil, err
	}
	addrFile := filepath.Join(state, "addr")
	cmd := exec.Command(bin,
		"--control-url", p.Control.Base,
		"--tenant", p.TenantID,
		"--endpoint", p.EndpointID,
		"--state-dir", state,
		"--listen", "127.0.0.1:0",
		"--addr-file", addrFile,
	)
	logf, err := os.Create(filepath.Join(outDir, "agent.log"))
	if err != nil {
		return "", nil, err
	}
	cmd.Stdout = logf
	cmd.Stderr = logf
	if err := cmd.Start(); err != nil {
		return "", nil, err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		body, err := os.ReadFile(addrFile)
		if err == nil && len(bytes.TrimSpace(body)) > 0 {
			return string(bytes.TrimSpace(body)), cmd, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = cmd.Process.Kill()
	return "", nil, fmt.Errorf("agent did not write %s", addrFile)
}

func startLogged(bin, logPath string, env []string) (*exec.Cmd, error) {
	cmd := exec.Command(bin)
	cmd.Env = testrig.MergeEnv(os.Environ(), env...)
	f, err := os.Create(logPath)
	if err != nil {
		return nil, err
	}
	cmd.Stdout = f
	cmd.Stderr = f
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd, nil
}

func freeAddr() (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		return "", err
	}
	return addr, nil
}

func waitFile(ctx context.Context, path string) error {
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if _, err := os.Stat(path); err == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for %s", path)
}

func waitStatus(ctx context.Context, rawURL string, pool *x509.CertPool) error {
	client := &http.Client{Timeout: 2 * time.Second}
	if pool != nil {
		client.Transport = &http.Transport{TLSClientConfig: &tls.Config{
			RootCAs: pool, MinVersion: tls.VersionTLS12,
		}}
	}
	deadline := time.Now().Add(30 * time.Second)
	var last error
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return err
		}
		res, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, res.Body)
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
			last = fmt.Errorf("status %d", res.StatusCode)
		} else {
			last = err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return last
}

func caPool(path string) (*x509.CertPool, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(body) {
		return nil, fmt.Errorf("ca pem")
	}
	return pool, nil
}

func apiJSON(ctx context.Context, client *http.Client, base, method, path, tenant string, body, dst any) error {
	var r io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, r)
	if err != nil {
		return err
	}
	if tenant != "" {
		req.Header.Set("X-Tenant-ID", tenant)
		req.Header.Set("X-Actor", "live-rig")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("%s %s: status %d", method, path, res.StatusCode)
	}
	if dst != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, dst); err != nil {
			return err
		}
	}
	return nil
}
