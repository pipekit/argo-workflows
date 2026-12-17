package fakesubstrate

import (
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIssuerToken(t *testing.T) {
	issuer, err := NewIssuer("https://issuer.example")
	require.NoError(t, err)
	raw, err := issuer.Sign(issuer.Claims("argo-e2e", "abc-1", "argo-agent:uid", 5*time.Minute))
	require.NoError(t, err)
	tok, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256})
	require.NoError(t, err)
	var claims jwt.Claims
	require.NoError(t, tok.Claims(&issuer.key.PublicKey, &claims))
	assert.Equal(t, "https://issuer.example", claims.Issuer)
	assert.Equal(t, "actor/argo-e2e/abc-1", claims.Subject)
	assert.Equal(t, jwt.Audience{"argo-agent:uid"}, claims.Audience)
	require.NoError(t, claims.Validate(jwt.Expected{Issuer: "https://issuer.example", AnyAudience: jwt.Audience{"argo-agent:uid"}, Time: time.Now()}))
}
