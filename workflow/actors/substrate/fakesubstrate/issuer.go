package fakesubstrate

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/stretchr/testify/require"
)

// Issuer is an actor token issuer, as Agent Substrate's: its Handler serves
// its OpenID discovery document and keys, and it signs tokens with a
// throwaway key.
type Issuer struct {
	URL string
	key *ecdsa.PrivateKey
	kid string
}

// NewIssuer returns the issuer whose Handler is served at url.
func NewIssuer(url string) (*Issuer, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	// A restarted issuer has a new key, so its ID is new too.
	return &Issuer{URL: url, key: key, kid: strconv.FormatInt(time.Now().UnixNano(), 36)}, nil
}

// StartIssuer serves an issuer over TLS until the test ends, or the returned
// server is closed. trustBundle is the path of a PEM file with its
// certificate.
func StartIssuer(t *testing.T) (issuer *Issuer, server *httptest.Server, trustBundle string) {
	t.Helper()
	issuer, err := NewIssuer("")
	require.NoError(t, err)
	server = httptest.NewTLSServer(issuer.Handler())
	t.Cleanup(server.Close)
	issuer.URL = server.URL
	trustBundle = filepath.Join(t.TempDir(), "trust-bundle.pem")
	require.NoError(t, os.WriteFile(trustBundle, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0o600))
	return issuer, server, trustBundle
}

// Handler serves the issuer's OpenID discovery document and keys.
func (i *Issuer) Handler() http.Handler {
	mux := http.NewServeMux()
	serve := func(path string, document func() any) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(document())
		})
	}
	serve("/.well-known/openid-configuration", func() any {
		return map[string]any{
			"issuer":                                i.URL,
			"jwks_uri":                              i.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{string(jose.ES256)},
			"subject_types_supported":               []string{"public"},
			"response_types_supported":              []string{"id_token"},
		}
	})
	serve("/keys", func() any {
		return jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &i.key.PublicKey, KeyID: i.kid, Algorithm: string(jose.ES256), Use: "sig"}}}
	})
	return mux
}

// Claims are the claims of the issuer's token for audience that names the
// actor.
func (i *Issuer) Claims(atespace, name, audience string, lifetime time.Duration) jwt.Claims {
	now := time.Now()
	return jwt.Claims{
		Issuer:   i.URL,
		Subject:  "actor/" + atespace + "/" + name,
		Audience: jwt.Audience{audience},
		IssuedAt: jwt.NewNumericDate(now),
		Expiry:   jwt.NewNumericDate(now.Add(lifetime)),
	}
}

// Sign returns the token with claims, signed with the issuer's key.
func (i *Issuer) Sign(claims jwt.Claims) (string, error) {
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: i.key}, (&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", i.kid))
	if err != nil {
		return "", err
	}
	return jwt.Signed(signer).Claims(claims).Serialize()
}
