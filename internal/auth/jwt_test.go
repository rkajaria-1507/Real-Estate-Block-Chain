package auth

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const testIssuer = "https://example.supabase.co/auth/v1"

type jwksServer struct {
	mu    sync.Mutex
	keys  []map[string]string
	hits  atomic.Int32
	srv   *httptest.Server
	fail  atomic.Bool
	delay time.Duration
}

func newJWKSServer(t *testing.T) *jwksServer {
	s := &jwksServer{}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.hits.Add(1)
		if s.delay > 0 {
			time.Sleep(s.delay)
		}
		if s.fail.Load() {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": s.keys})
	}))
	t.Cleanup(s.srv.Close)
	return s
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (s *jwksServer) addEC(kid string, k *ecdsa.PrivateKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = append(s.keys, map[string]string{
		"kty": "EC", "crv": "P-256", "kid": kid, "alg": "ES256", "use": "sig",
		"x": b64(k.X.FillBytes(make([]byte, 32))), "y": b64(k.Y.FillBytes(make([]byte, 32))),
	})
}

func (s *jwksServer) addRSA(kid string, k *rsa.PrivateKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = append(s.keys, map[string]string{
		"kty": "RSA", "kid": kid, "alg": "RS256", "n": b64(k.N.Bytes()), "e": b64(big.NewInt(int64(k.E)).Bytes()),
	})
}

func (s *jwksServer) addOct(kid string, secret []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = append(s.keys, map[string]string{"kty": "oct", "kid": kid, "alg": "HS256", "k": b64(secret)})
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newVerifier(t *testing.T, s *jwksServer, c *clock) *Verifier {
	t.Helper()
	v, err := NewVerifier(VerifierConfig{
		Issuer: testIssuer, Audience: "authenticated", JWKSURL: s.srv.URL,
		MinRefreshInterval: time.Minute, CacheTTL: time.Hour, Now: c.now,
		TrustMetadataEmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func baseClaims(now time.Time) jwt.MapClaims {
	return jwt.MapClaims{
		"iss": testIssuer, "aud": "authenticated", "sub": "9f6c6a8e-0d0b-4c39-9a51-2f3a7d1b2c3d",
		"exp": now.Add(15 * time.Minute).Unix(), "iat": now.Unix(), "email": "Person@Example.com",
		"role": "authenticated", "aal": "aal2", "session_id": "s-1",
		"user_metadata": map[string]any{"email_verified": true},
	}
}

func sign(t *testing.T, m jwt.SigningMethod, kid string, key any, c jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(m, c)
	if kid != "" {
		tok.Header["kid"] = kid
	}
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestVerifyValidTokens(t *testing.T) {
	ctx := context.Background()
	s := newJWKSServer(t)
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	s.addEC("ec1", ec)
	s.addRSA("rsa1", rk)
	c := &clock{t: time.Now()}
	v := newVerifier(t, s, c)

	id, err := v.Verify(ctx, sign(t, jwt.SigningMethodES256, "ec1", ec, baseClaims(c.now())))
	if err != nil {
		t.Fatal(err)
	}
	if id.Subject == "" || id.Email != "person@example.com" || !id.EmailVerified || id.AAL != "aal2" || id.SessionID != "s-1" {
		t.Fatalf("identity = %+v", id)
	}
	if _, err := v.Verify(ctx, sign(t, jwt.SigningMethodRS256, "rsa1", rk, baseClaims(c.now()))); err != nil {
		t.Fatalf("RS256: %v", err)
	}
	if s.hits.Load() != 1 {
		t.Fatalf("keys should be cached, fetched %d times", s.hits.Load())
	}
}

func TestVerifyRejects(t *testing.T) {
	ctx := context.Background()
	s := newJWKSServer(t)
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	other, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	rk, _ := rsa.GenerateKey(rand.Reader, 2048)
	secret := []byte("0123456789abcdef0123456789abcdef")
	s.addEC("ec1", ec)
	s.addRSA("rsa1", rk)
	s.addOct("hs1", secret)
	c := &clock{t: time.Now()}
	v := newVerifier(t, s, c)
	now := c.now()

	with := func(k string, val any) jwt.MapClaims {
		m := baseClaims(now)
		if val == nil {
			delete(m, k)
		} else {
			m[k] = val
		}
		return m
	}
	cases := map[string]string{
		"expired":           sign(t, jwt.SigningMethodES256, "ec1", ec, with("exp", now.Add(-time.Minute).Unix())),
		"no exp":            sign(t, jwt.SigningMethodES256, "ec1", ec, with("exp", nil)),
		"not yet valid":     sign(t, jwt.SigningMethodES256, "ec1", ec, with("nbf", now.Add(time.Minute).Unix())),
		"wrong issuer":      sign(t, jwt.SigningMethodES256, "ec1", ec, with("iss", "https://evil.example/auth/v1")),
		"wrong audience":    sign(t, jwt.SigningMethodES256, "ec1", ec, with("aud", "service_role")),
		"no subject":        sign(t, jwt.SigningMethodES256, "ec1", ec, with("sub", nil)),
		"anonymous":         sign(t, jwt.SigningMethodES256, "ec1", ec, with("is_anonymous", true)),
		"service role":      sign(t, jwt.SigningMethodES256, "ec1", ec, with("role", "service_role")),
		"wrong signer":      sign(t, jwt.SigningMethodES256, "ec1", other, baseClaims(now)),
		"no kid":            sign(t, jwt.SigningMethodES256, "", ec, baseClaims(now)),
		"HS256 with oct":    sign(t, jwt.SigningMethodHS256, "hs1", secret, baseClaims(now)),
		"RS256 on EC kid":   sign(t, jwt.SigningMethodRS256, "ec1", rk, baseClaims(now)),
		"ES256 on RSA kid":  sign(t, jwt.SigningMethodES256, "rsa1", ec, baseClaims(now)),
		"alg none":          noneToken(t, baseClaims(now)),
		"garbage":           "not.a.jwt",
		"issued in future":  sign(t, jwt.SigningMethodES256, "ec1", ec, with("iat", now.Add(10*time.Minute).Unix())),
		"tampered payload":  tamper(sign(t, jwt.SigningMethodES256, "ec1", ec, baseClaims(now))),
		"empty":             "",
		"wrong aud in list": sign(t, jwt.SigningMethodES256, "ec1", ec, with("aud", []string{"x", "y"})),
	}
	for name, tok := range cases {
		if _, err := v.Verify(ctx, tok); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: want ErrInvalidToken, got %v", name, err)
		}
	}
	// HS256 must be refused even when the attacker uses an RSA public key
	// (the classic confusion attack).
	pubDER := rk.N.Bytes()
	if _, err := v.Verify(ctx, sign(t, jwt.SigningMethodHS256, "rsa1", pubDER, baseClaims(now))); !errors.Is(err, ErrInvalidToken) {
		t.Error("HS256 signed with the RSA public key must be refused")
	}
	// Leeway: expired 20 s ago is still within 30 s skew.
	if _, err := v.Verify(ctx, sign(t, jwt.SigningMethodES256, "ec1", ec, with("exp", now.Add(-20*time.Second).Unix()))); err != nil {
		t.Errorf("30 s leeway not honoured: %v", err)
	}
}

func noneToken(t *testing.T, c jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodNone, c)
	tok.Header["kid"] = "ec1"
	s, err := tok.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func tamper(tok string) string {
	b := []byte(tok)
	// flip a character in the payload segment
	for i := len(b) / 2; i < len(b); i++ {
		if b[i] != '.' {
			if b[i] == 'A' {
				b[i] = 'B'
			} else {
				b[i] = 'A'
			}
			break
		}
	}
	return string(b)
}

func TestKeyRotationAndRefreshLimits(t *testing.T) {
	ctx := context.Background()
	s := newJWKSServer(t)
	k1, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	k2, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s.addEC("k1", k1)
	c := &clock{t: time.Now()}
	v := newVerifier(t, s, c)

	if _, err := v.Verify(ctx, sign(t, jwt.SigningMethodES256, "k1", k1, baseClaims(c.now()))); err != nil {
		t.Fatal(err)
	}
	// The provider rotates in k2. Within the minimum interval an unknown kid
	// must NOT trigger a fetch (random kids cannot make us hammer the IdP).
	s.addEC("k2", k2)
	c.add(10 * time.Second)
	if _, err := v.Verify(ctx, sign(t, jwt.SigningMethodES256, "k2", k2, baseClaims(c.now()))); err == nil {
		t.Fatal("unknown kid inside the refresh interval should fail")
	}
	if s.hits.Load() != 1 {
		t.Fatalf("fetches = %d, want 1", s.hits.Load())
	}
	// After the interval, the unknown kid triggers exactly one refresh.
	c.add(time.Minute)
	if _, err := v.Verify(ctx, sign(t, jwt.SigningMethodES256, "k2", k2, baseClaims(c.now()))); err != nil {
		t.Fatalf("rotated key: %v", err)
	}
	if s.hits.Load() != 2 {
		t.Fatalf("fetches = %d, want 2", s.hits.Load())
	}
	// Concurrent unknown kids share one fetch (singleflight).
	c.add(2 * time.Minute)
	s.delay = 50 * time.Millisecond
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			_, _ = v.Verify(ctx, sign(t, jwt.SigningMethodES256, "nope", k1, baseClaims(c.now())))
		})
	}
	wg.Wait()
	if got := s.hits.Load(); got != 3 {
		t.Fatalf("concurrent unknown kids caused %d fetches, want 3 total", got)
	}
	// Provider down: cached keys keep working after the TTL.
	s.delay = 0
	s.fail.Store(true)
	c.add(2 * time.Hour)
	if _, err := v.Verify(ctx, sign(t, jwt.SigningMethodES256, "k1", k1, baseClaims(c.now()))); err != nil {
		t.Fatalf("stale keys must keep working while the provider is down: %v", err)
	}
}

func TestEmailVerifiedSources(t *testing.T) {
	ctx := context.Background()
	s := newJWKSServer(t)
	ec, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	s.addEC("ec1", ec)
	c := &clock{t: time.Now()}
	v := newVerifier(t, s, c)
	strict, _ := NewVerifier(VerifierConfig{Issuer: testIssuer, Audience: "authenticated", JWKSURL: s.srv.URL, Now: c.now})

	m := baseClaims(c.now())
	m["email_verified"] = false // top-level claim wins over user_metadata
	id, err := v.Verify(ctx, sign(t, jwt.SigningMethodES256, "ec1", ec, m))
	if err != nil || id.EmailVerified {
		t.Fatalf("top-level false must win: %+v %v", id, err)
	}
	m = baseClaims(c.now())
	id, _ = strict.Verify(ctx, sign(t, jwt.SigningMethodES256, "ec1", ec, m))
	if id == nil || id.EmailVerified {
		t.Fatal("strict verifier must not trust user-writable user_metadata")
	}
	m["amr"] = []map[string]any{{"method": "otp", "timestamp": 1}}
	id, _ = strict.Verify(ctx, sign(t, jwt.SigningMethodES256, "ec1", ec, m))
	if id == nil || !id.EmailVerified {
		t.Fatal("an email one-time-code sign-in proves the mailbox")
	}
	m = baseClaims(c.now())
	m["aal"] = "aal3"
	id, _ = v.Verify(ctx, sign(t, jwt.SigningMethodES256, "ec1", ec, m))
	if id == nil || id.AAL != "aal1" {
		t.Fatal("unknown aal must degrade to aal1")
	}
}

func TestParseJWKSSkipsWeakKeys(t *testing.T) {
	small, _ := rsa.GenerateKey(rand.Reader, 1024)
	p384, _ := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	body, _ := json.Marshal(map[string]any{"keys": []map[string]string{
		{"kty": "RSA", "kid": "small", "n": b64(small.N.Bytes()), "e": "AQAB"},
		{"kty": "EC", "kid": "p384", "crv": "P-384", "x": b64(p384.X.Bytes()), "y": b64(p384.Y.Bytes())},
		{"kty": "EC", "kid": "offcurve", "crv": "P-256", "x": b64([]byte{1}), "y": b64([]byte{2})},
		{"kty": "oct", "kid": "sym", "k": "c2VjcmV0"},
	}})
	if _, err := ParseJWKS(bytesReader(body)); err == nil {
		t.Fatal("a JWKS of only weak or symmetric keys must be refused")
	}
}

func bytesReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }
