package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/SYLoop/agent-governance/auth"
	"github.com/SYLoop/agent-governance/console"
	"github.com/SYLoop/agent-governance/console/accounts"
	"github.com/SYLoop/agent-governance/console/catalog"
	"github.com/SYLoop/agent-governance/console/plane"
	"github.com/SYLoop/agent-governance/console/seed"
	spendc "github.com/SYLoop/agent-governance/contracts/spend"
	"github.com/SYLoop/agent-governance/observability"
	"github.com/SYLoop/agent-governance/services/api"
	"github.com/SYLoop/agent-governance/services/spend"
	"github.com/SYLoop/agent-governance/services/store"
	"github.com/jackc/pgx/v5"
)

func main() {
	ctx := context.Background()
	shutdown, err := observability.Install(ctx, "console")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = shutdown(context.Background()) }()
	e2e := os.Getenv("CONSOLE_E2E_SEED") == "1"
	admin := os.Getenv("GOVERNANCE_ADMIN_DATABASE_URL")
	if admin == "" && e2e {
		admin = os.Getenv("GOVERNANCE_TEST_DATABASE_URL")
	}
	appDSN := os.Getenv("GOVERNANCE_APP_DATABASE_URL")
	if admin == "" || (appDSN == "" && !e2e) {
		log.Fatal("GOVERNANCE_ADMIN_DATABASE_URL and GOVERNANCE_APP_DATABASE_URL are required")
	}
	role := os.Getenv("GOVERNANCE_APP_ROLE")
	if role == "" {
		role = "governance_app"
	}
	if appDSN == "" {
		appDSN, err = prepareAppRole(ctx, admin, role)
		if err != nil {
			log.Fatal(err)
		}
	}
	if err := store.Migrate(ctx, admin, role); err != nil {
		log.Fatal(err)
	}
	if err := accounts.Migrate(ctx, admin, role); err != nil {
		log.Fatal(err)
	}
	db, err := store.Open(ctx, appDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	acc, err := accounts.Open(ctx, appDSN)
	if err != nil {
		log.Fatal(err)
	}
	defer acc.Close()
	cat := catalog.New()
	spendURL := os.Getenv("CONSOLE_SPEND_URL")
	controlURL := os.Getenv("CONSOLE_CONTROL_URL")
	var ledger *spend.Service
	if e2e && spendURL == "" && controlURL == "" {
		// One ledger, mounted on the control plane, which is what Compose and
		// Helm point CONSOLE_SPEND_URL at.
		ledger = e2eLedger()
		srv := api.NewServer(db, nil)
		srv.Spend = spend.Handler(ledger)
		controlURL = listenHTTP("127.0.0.1:8767", srv.Handler())
		spendURL = controlURL
	} else {
		if e2e && spendURL == "" {
			ledger, spendURL = startE2ESpend()
		}
		if e2e && controlURL == "" {
			controlURL = startE2EAPI(db)
		}
	}
	if e2e {
		log.Print("CONSOLE_E2E_SEED is wiping tenant and account rows")
		if err := wipe(ctx, admin); err != nil {
			log.Fatal(err)
		}
		result, err := seed.Run(ctx, db, acc, cat, time.Now())
		if err != nil {
			log.Fatal(err)
		}
		result.ControlURL = controlURL
		result.SpendURL = spendURL
		if ledger != nil {
			if _, err := ledger.Ingest(ctx, spendc.UsageEvent{
				EventID: "e2e-usage-platform", TenantID: result.AlphaTenant, TeamID: result.TeamID,
				UserID: "admin", EndpointID: result.EndpointID, HarnessID: "grok", Model: "example-fast",
				SessionID: "e2e-session", InputTokens: 5000, Metering: spendc.MeteringAPIKey,
				OccurredAt: time.Now().UTC(),
			}); err != nil {
				log.Fatal(err)
			}
		}
		path := os.Getenv("CONSOLE_E2E_SEED_FILE")
		if path == "" {
			path = "e2e/seed.json"
		}
		raw, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(path, append(raw, '\n'), 0o644); err != nil {
			log.Fatal(err)
		}
	} else if err := bootstrap(ctx, db, acc); err != nil {
		log.Fatal(err)
	}
	handler, err := console.New(console.Deps{
		Accounts: acc, Plane: plane.NewPostgres(db), Catalog: cat,
		SpendURL: spendURL, ControlURL: controlURL,
		SecureCookie: os.Getenv("CONSOLE_COOKIE_SECURE") == "1",
		OIDC:         oidcSettings(),
	})
	if err != nil {
		log.Fatal(err)
	}
	addr := os.Getenv("CONSOLE_HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8088"
	}
	srv := &http.Server{Addr: addr, Handler: handler.Handler(), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("console listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

func e2eLedger() *spend.Service {
	raw, err := os.ReadFile("../services/spend/pricing.example.json")
	if err != nil {
		raw, err = os.ReadFile("services/spend/pricing.example.json")
	}
	if err != nil {
		log.Fatal(err)
	}
	table, err := spend.ParsePricing(raw)
	if err != nil {
		log.Fatal(err)
	}
	svc, err := spend.New(table, nil)
	if err != nil {
		log.Fatal(err)
	}
	return svc
}

func startE2ESpend() (*spend.Service, string) {
	svc := e2eLedger()
	return svc, listenHTTP("127.0.0.1:8766", spend.Handler(svc))
}

func startE2EAPI(db *store.DB) string {
	return listenHTTP("127.0.0.1:8767", api.NewServer(db, nil).Handler())
}

func listenHTTP(addr string, handler http.Handler) string {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	return "http://" + ln.Addr().String()
}

func bootstrap(ctx context.Context, db *store.DB, acc accounts.Store) error {
	email := strings.TrimSpace(os.Getenv("CONSOLE_BOOTSTRAP_EMAIL"))
	password := os.Getenv("CONSOLE_BOOTSTRAP_PASSWORD")
	if email == "" && password == "" {
		return nil
	}
	if email == "" || password == "" {
		return errors.New("CONSOLE_BOOTSTRAP_EMAIL and CONSOLE_BOOTSTRAP_PASSWORD are both required")
	}
	if _, err := acc.Authenticate(ctx, email, password); err == nil {
		return nil
	}
	name := os.Getenv("CONSOLE_BOOTSTRAP_TENANT")
	if strings.TrimSpace(name) == "" {
		name = "local"
	}
	tenant, err := db.CreateTenant(ctx, email, name, "oss", 30, time.Now())
	if err != nil {
		return err
	}
	_, err = acc.Create(ctx, tenant.ID, email, "admin", password, "")
	return err
}

func wipe(ctx context.Context, adminDSN string) error {
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `DELETE FROM console_accounts`); err != nil {
		return err
	}
	// Session, kill, and spend tables reference tenants, so they go first.
	_, err = conn.Exec(ctx, `
		TRUNCATE spend_overrides, spend_holds, spend_high_water, spend_periods,
		         spend_ledger, spend_budgets,
		         session_events, kill_deliveries, kill_switches, harness_sessions,
		         endpoint_certs, enrolment_tokens,
		         audit_log, policy_pushes, policy_assignments, policy_versions,
		         policies, harness_instances, endpoints, users, tenants`)
	return err
}

func prepareAppRole(ctx context.Context, adminDSN, role string) (string, error) {
	if role != "governance_app" {
		return "", errors.New("e2e app role setup only creates governance_app")
	}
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
	u.User = url.UserPassword(role, role)
	return u.String(), nil
}

// oidcSettings reads the Auth0 login settings. The access token is verified
// against AUTH_JWKS_URL with CONSOLE_OIDC_AUDIENCE as the expected audience.
func oidcSettings() console.OIDCSettings {
	o := console.OIDCSettings{
		Issuer:       os.Getenv("CONSOLE_OIDC_ISSUER"),
		ClientID:     os.Getenv("CONSOLE_OIDC_CLIENT_ID"),
		ClientSecret: os.Getenv("CONSOLE_OIDC_CLIENT_SECRET"),
		RedirectURL:  os.Getenv("CONSOLE_OIDC_REDIRECT_URL"),
		Audience:     os.Getenv("CONSOLE_OIDC_AUDIENCE"),
	}
	if !o.Enabled() {
		return o
	}
	v, err := auth.NewVerifier(auth.Config{Issuer: o.Issuer, Audience: o.Audience, JWKSURL: os.Getenv("AUTH_JWKS_URL")})
	if err != nil {
		log.Fatalf("console oidc: %v", err)
	}
	o.Verifier = v
	return o
}
