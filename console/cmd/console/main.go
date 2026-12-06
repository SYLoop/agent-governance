package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/yansigit/agent-governance/console"
	"github.com/yansigit/agent-governance/console/accounts"
	"github.com/yansigit/agent-governance/console/catalog"
	"github.com/yansigit/agent-governance/console/plane"
	"github.com/yansigit/agent-governance/console/seed"
	"github.com/yansigit/agent-governance/services/store"
)

func main() {
	ctx := context.Background()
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
	var err error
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
	if e2e {
		log.Print("CONSOLE_E2E_SEED is wiping tenant and account rows")
		if err := wipe(ctx, admin); err != nil {
			log.Fatal(err)
		}
		result, err := seed.Run(ctx, db, acc, cat, time.Now())
		if err != nil {
			log.Fatal(err)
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
		SecureCookie: os.Getenv("CONSOLE_COOKIE_SECURE") == "1",
		OIDC: console.OIDCSettings{
			Issuer:      os.Getenv("CONSOLE_OIDC_ISSUER"),
			ClientID:    os.Getenv("CONSOLE_OIDC_CLIENT_ID"),
			RedirectURL: os.Getenv("CONSOLE_OIDC_REDIRECT_URL"),
		},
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
	// Session and kill tables reference tenants, so they go first.
	_, err = conn.Exec(ctx, `
		TRUNCATE session_events, kill_deliveries, kill_switches, harness_sessions,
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
