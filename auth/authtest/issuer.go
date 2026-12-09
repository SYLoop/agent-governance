// Package authtest is a local RS256 token issuer for tests and the
// federation end-to-end run. It stands in for Auth0 until a tenant exists;
// production never loads it.
package authtest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// Issuer signs tokens with one RSA key.
type Issuer struct {
	Key *rsa.PrivateKey
	KID string
}

// New generates a 2048-bit key.
func New(kid string) (*Issuer, error) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return nil, err
	}
	return &Issuer{Key: k, KID: kid}, nil
}

// Load reads a PKCS#8 PEM key written by Save.
func Load(path, kid string) (*Issuer, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	blk, _ := pem.Decode(b)
	if blk == nil {
		return nil, errors.New("authtest: no PEM block")
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, err
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("authtest: not an RSA key")
	}
	return &Issuer{Key: rk, KID: kid}, nil
}

// Save writes the private key (0600).
func (i *Issuer) Save(path string) error {
	der, err := x509.MarshalPKCS8PrivateKey(i.Key)
	if err != nil {
		return err
	}
	return os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600)
}

// JWKS is the public key set, as an OIDC provider would serve it.
func (i *Issuer) JWKS() ([]byte, error) {
	return json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{
		Key: &i.Key.PublicKey, KeyID: i.KID, Algorithm: string(jose.RS256), Use: "sig",
	}}})
}

// Token describes one access token.
type Token struct {
	Issuer   string
	Audience string
	Subject  string
	TenantID string
	Roles    []string
	TTL      time.Duration // negative for an already-expired token
	Now      time.Time
}

// Mint signs t.
func (i *Issuer) Mint(t Token) (string, error) {
	sig, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: i.Key},
		(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", i.KID))
	if err != nil {
		return "", err
	}
	now := t.Now
	if now.IsZero() {
		now = time.Now()
	}
	std := jwt.Claims{
		Issuer:   t.Issuer,
		Subject:  t.Subject,
		Audience: jwt.Audience{t.Audience},
		IssuedAt: jwt.NewNumericDate(now),
		Expiry:   jwt.NewNumericDate(now.Add(t.TTL)),
	}
	custom := map[string]any{"tenant_id": t.TenantID, "https://agent-governance/roles": t.Roles}
	return jwt.Signed(sig).Claims(std).Claims(custom).Serialize()
}
