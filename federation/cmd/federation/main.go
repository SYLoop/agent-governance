// Command federation runs one federation process:
//
//	federation governance   governance subgraph (CONTROL_PLANE_URL)
//	federation spend        spend subgraph (SPEND_URL)
//	federation retrieval    retrieval subgraph (RETRIEVAL_URL)
//	federation dataplatform data-platform subgraph (DATA_PLATFORM_URL,
//	                        DATA_PLATFORM_API_KEY, DATA_PLATFORM_TENANT_ID)
//	federation edge         JWT edge in front of the Apollo Router (ROUTER_URL)
//
// All of them read AUTH_ISSUER, AUTH_AUDIENCE, AUTH_JWKS_URL and LISTEN_ADDR.
// The edge exists because the Router's own JWT plugin needs a GraphOS
// license; validation here keeps the gateway free of Apollo cloud.
package main

import (
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"time"

	"github.com/SYProds/agent-governance/auth"
	"github.com/SYProds/agent-governance/federation/dataplatform"
	"github.com/SYProds/agent-governance/federation/governance"
	"github.com/SYProds/agent-governance/federation/retrieval"
	"github.com/SYProds/agent-governance/federation/spend"
	"github.com/SYProds/agent-governance/federation/subgraph"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: federation governance|spend|retrieval|dataplatform|edge")
	}
	v, err := auth.NewVerifier(auth.Config{
		Issuer:   os.Getenv("AUTH_ISSUER"),
		Audience: os.Getenv("AUTH_AUDIENCE"),
		JWKSURL:  os.Getenv("AUTH_JWKS_URL"),
	})
	if err != nil {
		log.Fatal(err)
	}
	var h http.Handler
	switch os.Args[1] {
	case "governance":
		r := &governance.Resolver{ControlPlane: subgraph.NewUpstream(need("CONTROL_PLANE_URL"))}
		h = subgraph.Handler(governance.NewExecutableSchema(governance.Config{Resolvers: r}), v)
	case "spend":
		r := &spend.Resolver{Rollups: subgraph.NewUpstream(need("SPEND_URL"))}
		h = subgraph.Handler(spend.NewExecutableSchema(spend.Config{Resolvers: r}), v)
	case "retrieval":
		r := &retrieval.Resolver{RAG: subgraph.NewUpstream(need("RETRIEVAL_URL"))}
		r.RAG.Client.Timeout = 30 * time.Second // the platform generates and grades an answer per query
		h = subgraph.Handler(retrieval.NewExecutableSchema(retrieval.Config{Resolvers: r}), v)
	case "dataplatform":
		r := &dataplatform.Resolver{Read: subgraph.NewUpstream(need("DATA_PLATFORM_URL")), APIKey: need("DATA_PLATFORM_API_KEY"), TenantID: need("DATA_PLATFORM_TENANT_ID")}
		h = subgraph.Handler(dataplatform.NewExecutableSchema(dataplatform.Config{Resolvers: r}), v)
	case "edge":
		target, err := url.Parse(need("ROUTER_URL"))
		if err != nil {
			log.Fatal(err)
		}
		mux := http.NewServeMux()
		mux.Handle("/", v.Middleware(http.MaxBytesHandler(httputil.NewSingleHostReverseProxy(target), 1<<20)))
		mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
		h = mux
	default:
		log.Fatalf("unknown process %q", os.Args[1])
	}
	addr := need("LISTEN_ADDR")
	log.Printf("%s listening on %s", os.Args[1], addr)
	srv := &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(srv.ListenAndServe())
}

func need(k string) string {
	v := os.Getenv(k)
	if v == "" {
		log.Fatalf("%s is required", k)
	}
	return v
}
