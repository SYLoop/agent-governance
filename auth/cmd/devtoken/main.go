// Command devtoken is a local stand-in issuer for end-to-end runs:
//
//	devtoken keygen -dir DIR             writes DIR/key.pem and DIR/jwks.json
//	devtoken mint -key DIR/key.pem ...   prints one access token
//
// It never talks to Auth0 and is not deployed.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SYProds/agent-governance/auth/authtest"
)

const kid = "devtoken-1"

func main() {
	if len(os.Args) < 2 {
		fail("usage: devtoken keygen|mint [flags]")
	}
	switch os.Args[1] {
	case "keygen":
		fs := flag.NewFlagSet("keygen", flag.ExitOnError)
		dir := fs.String("dir", ".", "output directory")
		_ = fs.Parse(os.Args[2:])
		iss, err := authtest.New(kid)
		check(err)
		check(iss.Save(filepath.Join(*dir, "key.pem")))
		jwks, err := iss.JWKS()
		check(err)
		check(os.WriteFile(filepath.Join(*dir, "jwks.json"), jwks, 0o644))
	case "mint":
		fs := flag.NewFlagSet("mint", flag.ExitOnError)
		key := fs.String("key", "key.pem", "private key")
		issuer := fs.String("iss", "", "issuer")
		aud := fs.String("aud", "", "audience")
		sub := fs.String("sub", "dev|user", "subject")
		tenant := fs.String("tenant", "", "tenant_id claim")
		roles := fs.String("roles", "", "comma-separated roles claim")
		ttl := fs.Duration("ttl", 15*time.Minute, "lifetime; negative mints an expired token")
		_ = fs.Parse(os.Args[2:])
		iss, err := authtest.Load(*key, kid)
		check(err)
		var rs []string
		if *roles != "" {
			rs = strings.Split(*roles, ",")
		}
		tok, err := iss.Mint(authtest.Token{Issuer: *issuer, Audience: *aud, Subject: *sub, TenantID: *tenant, Roles: rs, TTL: *ttl})
		check(err)
		fmt.Println(tok)
	default:
		fail("unknown command " + os.Args[1])
	}
}

func check(err error) {
	if err != nil {
		fail(err.Error())
	}
}

func fail(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(2)
}
