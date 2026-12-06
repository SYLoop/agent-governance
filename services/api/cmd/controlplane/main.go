package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/yansigit/agent-governance/services/api"
	"github.com/yansigit/agent-governance/services/policy/metrics"
	"github.com/yansigit/agent-governance/services/store"
)

func main() {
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
	srv := &http.Server{
		Addr:              addr,
		Handler:           api.NewServer(db, metrics.New()).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("control plane listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
