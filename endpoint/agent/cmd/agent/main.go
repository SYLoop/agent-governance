package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"syscall"

	"github.com/SYProds/agent-governance/endpoint/agent/runtime"
	"github.com/SYProds/agent-governance/observability"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

func main() {
	fs := flag.NewFlagSet("agent", flag.ExitOnError)
	controlURL := fs.String("control-url", "", "control plane base URL")
	tenant := fs.String("tenant", "", "tenant id")
	endpoint := fs.String("endpoint", "", "endpoint id")
	actor := fs.String("actor", "endpoint-agent", "actor recorded on kill reports")
	stateDir := fs.String("state-dir", "", "directory for the offline event queue")
	listen := fs.String("listen", "127.0.0.1:0", "loopback address for agentctl")
	addrFile := fs.String("addr-file", "", "file that receives the listen URL")
	bufferMax := fs.Int("buffer-max", 1000, "maximum queued events before backpressure")
	waitMS := fs.Int("wait-ms", 2000, "control-plane long-poll wait")
	tokenURL := fs.String("token-url", "", "OAuth token URL for M2M auth, e.g. https://<tenant>/oauth/token; the secret is read from AGENT_CLIENT_SECRET")
	clientID := fs.String("client-id", "", "M2M client id (with -token-url)")
	audience := fs.String("audience", "", "API audience (with -token-url)")
	if err := fs.Parse(os.Args[1:]); err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	shutdown, err := observability.Install(ctx, "endpoint")
	if err != nil {
		log.Fatal(err)
	}
	defer func() { _ = shutdown(context.Background()) }()
	var transport http.RoundTripper
	if *tokenURL != "" {
		secret := os.Getenv("AGENT_CLIENT_SECRET")
		if *clientID == "" || *audience == "" || secret == "" {
			log.Fatal("-token-url needs -client-id, -audience and AGENT_CLIENT_SECRET")
		}
		cc := clientcredentials.Config{ClientID: *clientID, ClientSecret: secret, TokenURL: *tokenURL, EndpointParams: url.Values{"audience": {*audience}}}
		transport = &oauth2.Transport{Source: cc.TokenSource(ctx)}
	}
	agent, err := runtime.Start(ctx, runtime.Config{
		ControlURL: *controlURL,
		TenantID:   *tenant,
		EndpointID: *endpoint,
		Actor:      *actor,
		StateDir:   *stateDir,
		ListenAddr: *listen,
		AddrFile:   *addrFile,
		BufferMax:  *bufferMax,
		WaitMS:     *waitMS,
		Transport:  transport,
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("endpoint agent listening on %s", agent.Addr())
	<-ctx.Done()
	if err := agent.Close(); err != nil {
		log.Fatal(err)
	}
}
