package testutil

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// IdP is a stand-in for Supabase Auth: it serves a JWKS and mints ES256
// access tokens with the claims Supabase puts in them.
type IdP struct {
	URL    string // issuer
	key    *ecdsa.PrivateKey
	kid    string
	server *httptest.Server
}

var (
	idpOnce sync.Once
	idp     *IdP
)

// Provider returns the process-wide test identity provider.
func Provider() *IdP {
	idpOnce.Do(func() {
		k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			panic(err)
		}
		p := &IdP{key: k, kid: "test-key-1"}
		b64 := func(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
		x, y := make([]byte, 32), make([]byte, 32)
		k.X.FillBytes(x)
		k.Y.FillBytes(y)
		jwks, _ := json.Marshal(map[string]any{"keys": []map[string]string{{
			"kty": "EC", "crv": "P-256", "kid": p.kid, "alg": "ES256", "use": "sig", "x": b64(x), "y": b64(y),
		}}})
		p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(jwks)
		}))
		p.URL = p.server.URL + "/auth/v1"
		idp = p
	})
	return idp
}

// JWKSURL is where the keys are served.
func (p *IdP) JWKSURL() string { return p.server.URL + "/auth/v1/.well-known/jwks.json" }

// TokenOpts adjusts a minted token.
type TokenOpts struct {
	Email         string
	EmailVerified *bool // nil: true
	AAL           string
	TTL           time.Duration
}

// Token mints an access token for subject.
func (p *IdP) Token(subject string, o TokenOpts) string {
	if o.AAL == "" {
		o.AAL = "aal2"
	}
	if o.TTL == 0 {
		o.TTL = time.Hour
	}
	verified := true
	if o.EmailVerified != nil {
		verified = *o.EmailVerified
	}
	now := time.Now()
	c := jwt.MapClaims{
		"iss": p.URL, "aud": "authenticated", "sub": subject, "role": "authenticated",
		"iat": now.Unix(), "exp": now.Add(o.TTL).Unix(), "aal": o.AAL, "session_id": "sess-" + subject,
		"email": o.Email, "email_verified": verified, "is_anonymous": false,
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodES256, c)
	tok.Header["kid"] = p.kid
	s, err := tok.SignedString(p.key)
	if err != nil {
		panic(err)
	}
	return s
}
