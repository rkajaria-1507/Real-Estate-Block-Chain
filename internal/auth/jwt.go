package auth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/sync/singleflight"
)

// Identity is what a verified access token says about the caller. It is
// identity only; what the caller may do comes from registry.actor.
type Identity struct {
	Subject       string
	Email         string // lower-cased
	EmailVerified bool
	AAL           string // "aal1" or "aal2"
	SessionID     string
	ExpiresAt     time.Time
}

// VerifierConfig configures a Verifier.
type VerifierConfig struct {
	Issuer   string // e.g. https://<ref>.supabase.co/auth/v1
	Audience string // "authenticated" for Supabase
	JWKSURL  string // default {Issuer}/.well-known/jwks.json
	// Leeway tolerates clock skew on exp/nbf/iat (default 30 s).
	Leeway time.Duration
	// MinRefreshInterval bounds how often an unknown kid can trigger a JWKS
	// fetch, so a flood of tokens with random kids cannot make us hammer the
	// provider (default 1 min).
	MinRefreshInterval time.Duration
	// CacheTTL is how long fetched keys are used before a background-free
	// refresh on the next request (default 1 h). Keys outlive it if the
	// provider is unreachable: availability over rotation latency.
	CacheTTL time.Duration
	// TrustMetadataEmailVerified accepts user_metadata.email_verified when the
	// top-level email_verified claim is absent (Supabase puts it there). That
	// object is writable by the user through the provider's update-user call,
	// so this is only sound when the provider refuses sessions for unconfirmed
	// emails (Supabase "Confirm email" on, which is a launch gate). With it
	// false, only a top-level claim or a one-time-code sign-in counts.
	TrustMetadataEmailVerified bool
	HTTPClient                 *http.Client
	Logger                     *slog.Logger
	Now                        func() time.Time
}

// Verifier checks provider-issued JWTs against the provider's JWKS.
//
// It uses golang-jwt/jwt/v5 for parsing and claim validation and keeps its
// own small JWKS cache rather than a JWKS library, so the refresh policy
// (singleflight, minimum interval on unknown kid, keep stale keys on fetch
// failure) and the accepted key types (EC P-256, RSA >= 2048; never
// symmetric) are explicit and tested here.
type Verifier struct {
	cfg    VerifierConfig
	parser *jwt.Parser
	sf     singleflight.Group

	mu          sync.RWMutex
	keys        map[string]jwk
	fetchedAt   time.Time
	lastAttempt time.Time
}

type jwk struct {
	alg string // "ES256" | "RS256"
	key any    // *ecdsa.PublicKey | *rsa.PublicKey
}

// ErrInvalidToken is returned for every verification failure; the cause is
// wrapped for logs but never shown to callers.
var ErrInvalidToken = errors.New("auth: invalid token")

// NewVerifier builds a verifier. It does not fetch keys until first use.
func NewVerifier(cfg VerifierConfig) (*Verifier, error) {
	if cfg.Issuer == "" || cfg.Audience == "" {
		return nil, errors.New("auth: issuer and audience are required")
	}
	if cfg.JWKSURL == "" {
		cfg.JWKSURL = strings.TrimRight(cfg.Issuer, "/") + "/.well-known/jwks.json"
	}
	if cfg.Leeway == 0 {
		cfg.Leeway = 30 * time.Second
	}
	if cfg.MinRefreshInterval == 0 {
		cfg.MinRefreshInterval = time.Minute
	}
	if cfg.CacheTTL == 0 {
		cfg.CacheTTL = time.Hour
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 5 * time.Second}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	v := &Verifier{cfg: cfg, keys: map[string]jwk{}}
	v.parser = jwt.NewParser(
		// Only asymmetric algorithms: HS256 would let anyone holding the
		// (shared) secret mint tokens, and "none" is never acceptable.
		jwt.WithValidMethods([]string{jwt.SigningMethodES256.Alg(), jwt.SigningMethodRS256.Alg()}),
		jwt.WithIssuer(cfg.Issuer),
		jwt.WithAudience(cfg.Audience),
		jwt.WithLeeway(cfg.Leeway),
		jwt.WithExpirationRequired(),
		jwt.WithIssuedAt(),
		jwt.WithTimeFunc(cfg.Now),
	)
	return v, nil
}

// supabaseClaims are the claims we read. Unknown claims are ignored.
type supabaseClaims struct {
	jwt.RegisteredClaims
	Email         string `json:"email"`
	EmailVerified *bool  `json:"email_verified"`
	UserMetadata  struct {
		EmailVerified *bool `json:"email_verified"`
	} `json:"user_metadata"`
	AAL         string `json:"aal"`
	AMR         []amr  `json:"amr"`
	SessionID   string `json:"session_id"`
	Role        string `json:"role"`
	IsAnonymous bool   `json:"is_anonymous"`
}

type amr struct {
	Method string `json:"method"`
}

// UnmarshalJSON accepts amr entries as objects (Supabase) or strings (RFC 8176).
func (a *amr) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err == nil {
		a.Method = s
		return nil
	}
	var o struct {
		Method string `json:"method"`
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	a.Method = o.Method
	return nil
}

const maxTokenLen = 8 << 10

// Verify checks signature, algorithm, issuer, audience and times, and
// returns the identity. Every failure wraps ErrInvalidToken.
func (v *Verifier) Verify(ctx context.Context, raw string) (*Identity, error) {
	if raw == "" || len(raw) > maxTokenLen {
		return nil, fmt.Errorf("%w: empty or oversized", ErrInvalidToken)
	}
	var c supabaseClaims
	_, err := v.parser.ParseWithClaims(raw, &c, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, errors.New("token has no kid")
		}
		k, err := v.key(ctx, kid)
		if err != nil {
			return nil, err
		}
		if k.alg != t.Method.Alg() {
			// A key is only ever used with its own algorithm: this blocks
			// algorithm confusion even between the two allowed methods.
			return nil, fmt.Errorf("token alg %s does not match key alg %s", t.Method.Alg(), k.alg)
		}
		return k.key, nil
	})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	if c.Subject == "" {
		return nil, fmt.Errorf("%w: no subject", ErrInvalidToken)
	}
	if c.IsAnonymous {
		return nil, fmt.Errorf("%w: anonymous session", ErrInvalidToken)
	}
	if c.Role != "" && c.Role != "authenticated" {
		return nil, fmt.Errorf("%w: role claim %q", ErrInvalidToken, c.Role)
	}
	id := &Identity{
		Subject:   c.Subject,
		Email:     strings.ToLower(strings.TrimSpace(c.Email)),
		AAL:       "aal1",
		SessionID: c.SessionID,
	}
	if c.AAL == "aal2" {
		id.AAL = "aal2"
	}
	if c.ExpiresAt != nil {
		id.ExpiresAt = c.ExpiresAt.Time
	}
	id.EmailVerified = v.emailVerified(&c)
	return id, nil
}

// emailVerified decides from the most trustworthy source available:
// a top-level claim, then a sign-in method that proves control of the
// mailbox, then (if trusted) user_metadata.
func (v *Verifier) emailVerified(c *supabaseClaims) bool {
	if c.Email == "" {
		return false
	}
	if c.EmailVerified != nil {
		return *c.EmailVerified
	}
	for _, m := range c.AMR {
		switch m.Method {
		case "otp", "magiclink", "email/signup", "invite", "recovery":
			return true
		}
	}
	if v.cfg.TrustMetadataEmailVerified && c.UserMetadata.EmailVerified != nil {
		return *c.UserMetadata.EmailVerified
	}
	return false
}

func (v *Verifier) key(ctx context.Context, kid string) (jwk, error) {
	now := v.cfg.Now()
	v.mu.RLock()
	k, ok := v.keys[kid]
	fresh := !v.fetchedAt.IsZero() && now.Sub(v.fetchedAt) < v.cfg.CacheTTL
	canRetry := now.Sub(v.lastAttempt) >= v.cfg.MinRefreshInterval
	v.mu.RUnlock()
	if ok && fresh {
		return k, nil
	}
	if !canRetry {
		if ok {
			return k, nil // stale but usable; refresh is rate-limited
		}
		return jwk{}, fmt.Errorf("unknown key id %q", kid)
	}
	if err := v.refresh(ctx); err != nil {
		v.cfg.Logger.Warn("jwks refresh failed", "err", err)
	}
	v.mu.RLock()
	defer v.mu.RUnlock()
	if k, ok := v.keys[kid]; ok {
		return k, nil
	}
	return jwk{}, fmt.Errorf("unknown key id %q", kid)
}

// refresh fetches the JWKS once for all concurrent callers.
func (v *Verifier) refresh(ctx context.Context) error {
	_, err, _ := v.sf.Do("jwks", func() (any, error) {
		v.mu.Lock()
		if v.cfg.Now().Sub(v.lastAttempt) < v.cfg.MinRefreshInterval {
			v.mu.Unlock()
			return nil, nil // another caller refreshed a moment ago
		}
		v.lastAttempt = v.cfg.Now()
		v.mu.Unlock()

		// Detached from the request: one slow client must not cancel the
		// fetch every other waiter depends on.
		fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		keys, err := v.fetch(fctx)
		if err != nil {
			return nil, err
		}
		v.mu.Lock()
		v.keys, v.fetchedAt = keys, v.cfg.Now()
		v.mu.Unlock()
		return nil, nil
	})
	return err
}

func (v *Verifier) fetch(ctx context.Context) (map[string]jwk, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.cfg.JWKSURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	res, err := v.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch jwks: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch jwks: status %d", res.StatusCode)
	}
	return ParseJWKS(io.LimitReader(res.Body, 1<<20))
}

// ParseJWKS reads a JWK set, keeping only signature keys we accept: EC P-256
// (ES256) and RSA of at least 2048 bits (RS256). Symmetric keys are ignored.
func ParseJWKS(r io.Reader) (map[string]jwk, error) {
	var set struct {
		Keys []struct {
			Kty string `json:"kty"`
			Kid string `json:"kid"`
			Alg string `json:"alg"`
			Use string `json:"use"`
			Crv string `json:"crv"`
			X   string `json:"x"`
			Y   string `json:"y"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(r).Decode(&set); err != nil {
		return nil, fmt.Errorf("decode jwks: %w", err)
	}
	out := map[string]jwk{}
	for _, k := range set.Keys {
		if k.Kid == "" || (k.Use != "" && k.Use != "sig") {
			continue
		}
		switch k.Kty {
		case "EC":
			if k.Crv != "P-256" || (k.Alg != "" && k.Alg != "ES256") {
				continue
			}
			x, err1 := base64.RawURLEncoding.DecodeString(k.X)
			y, err2 := base64.RawURLEncoding.DecodeString(k.Y)
			if err1 != nil || err2 != nil || len(x) != 32 || len(y) != 32 {
				continue
			}
			// ParseUncompressedPublicKey rejects points not on the curve.
			pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), append(append([]byte{4}, x...), y...))
			if err != nil {
				continue
			}
			out[k.Kid] = jwk{alg: "ES256", key: pub}
		case "RSA":
			if k.Alg != "" && k.Alg != "RS256" {
				continue
			}
			n, err1 := b64int(k.N)
			e, err2 := b64int(k.E)
			if err1 != nil || err2 != nil || n.BitLen() < 2048 || !e.IsInt64() || e.Int64() < 3 || e.Int64() > 1<<31-1 {
				continue
			}
			out[k.Kid] = jwk{alg: "RS256", key: &rsa.PublicKey{N: n, E: int(e.Int64())}}
		}
	}
	if len(out) == 0 {
		return nil, errors.New("jwks holds no usable signing keys")
	}
	return out, nil
}

func b64int(s string) (*big.Int, error) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
	if err != nil || len(b) == 0 {
		return nil, errors.New("bad base64url integer")
	}
	return new(big.Int).SetBytes(b), nil
}
