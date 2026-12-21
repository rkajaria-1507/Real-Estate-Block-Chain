// Package config reads service configuration from the environment. Every knob
// that encodes an undecided product question (document sharing, billing
// policy, anchoring backend) is configuration with a safe default, so changing
// the decision is a deploy, not a code change.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// SharingMode controls whether catalog documents are visible beyond the
// organisations that asked for them (doc 05 s5). Undecided: default off.
type SharingMode string

// Sharing modes.
const (
	SharingOff     SharingMode = "off"
	SharingCatalog SharingMode = "catalog"
)

// Config is the full service configuration.
type Config struct {
	Env           string // "development" | "production"
	HTTPAddr      string
	DatabaseURL   string
	RunMigrations bool
	// MigrationDatabaseURL, if set, is used only to apply migrations at
	// start-up, so the serving pool (DATABASE_URL) can stay least-privilege.
	// Point it at a session-mode connection: goose holds an advisory lock for
	// the whole run, which a transaction pooler cannot keep.
	MigrationDatabaseURL string
	// MigrationBaseline marks migrations 0..N as applied before goose runs,
	// for a database where they were applied outside goose. 0 = off.
	MigrationBaseline int
	// ProvisionAppRole creates (or re-passwords) the DATABASE_URL login role
	// over the migration connection, as a member of registry_app.
	ProvisionAppRole bool
	// DemoAutoSeed loads the fictional demo data at start-up when the
	// database is empty. Refused in production.
	DemoAutoSeed    bool
	BlobBackend     string // "fs" | "postgres"
	BlobDir         string
	BlobMasterKey   []byte // 32 bytes, AES-256 key-encryption key
	BlobMasterKeyID string
	// HSTS sends Strict-Transport-Security (on outside development and test).
	HSTS             bool
	MaxUploadBytes   int64
	ReviewSLA        time.Duration
	SearchSLA        time.Duration
	SearchExpressSLA time.Duration

	DocumentSharing SharingMode
	CatalogOrgKinds []string // org kinds that may see catalog docs when sharing is on

	BillingPolicy string // name of the billing.Policy to use: "free" or "credits"
	// CreditsPerUnlock is the flat price of an unlock under the credits policy.
	CreditsPerUnlock int64
	// PaymentProvider names the gateway credits are bought through. Empty
	// turns buying off; "stub" is a no-money stand-in for development, tests
	// and demos and is refused in production.
	PaymentProvider      string
	PaymentWebhookSecret string

	// Anchor configures checkpoints and witnesses (ANCHOR_WITNESSES etc.).
	Anchor           AnchorConfig
	AnchorInterval   time.Duration
	AnchorBatchMax   int
	AnchorMaxWait    time.Duration
	EmbeddedWorker   bool // run the anchor worker inside the api process (dev convenience)
	Fabric           FabricConfig
	TrustedProxyHops int

	// Auth configures verification of identity-provider tokens (ADR 0008).
	Auth AuthConfig

	// CronSecret guards the scheduled-job endpoints (/internal/cron/*). Empty
	// disables them. Vercel Cron sends it as "Authorization: Bearer <secret>".
	CronSecret string
}

// AuthConfig holds the identity-provider settings.
type AuthConfig struct {
	Issuer   string // AUTH_ISSUER, e.g. https://<ref>.supabase.co/auth/v1
	Audience string // AUTH_AUDIENCE, default "authenticated"
	JWKSURL  string // AUTH_JWKS_URL, default {Issuer}/.well-known/jwks.json
	// MFARequired refuses aal1 sessions for platform roles and
	// customer_admin (MFA_REQUIRED; default true outside development/test).
	MFARequired bool
	// TrustMetadataEmailVerified: see auth.VerifierConfig.
	TrustMetadataEmailVerified bool
}

// SupabaseIssuer is the issuer of the project the platform uses today. It is
// public (it appears in every token and in the web app's bundle); keeping it
// here as the default means preview and production need no extra setting.
const SupabaseIssuer = "https://prsotseqsfcfalbafaav.supabase.co/auth/v1"

// FabricConfig holds the Fabric Gateway connection settings.
type FabricConfig struct {
	PeerEndpoint string
	GatewayPeer  string // TLS server name override
	TLSCertPath  string
	MSPID        string
	CertPath     string
	KeyPath      string
	Channel      string
	Chaincode    string
	StateCode    string
}

// Load reads configuration and validates it. It fails closed: an invalid
// value is an error, never silently replaced by a default.
func Load() (Config, error) {
	var errs []error
	c := Config{
		Env:                  str("APP_ENV", "development"),
		HTTPAddr:             str("HTTP_ADDR", defaultAddr()),
		DatabaseURL:          str("DATABASE_URL", ""),
		RunMigrations:        boolean("RUN_MIGRATIONS", true, &errs),
		MigrationDatabaseURL: str("MIGRATION_DATABASE_URL", ""),
		MigrationBaseline:    integer("MIGRATION_BASELINE", 0, &errs),
		ProvisionAppRole:     boolean("PROVISION_APP_ROLE", false, &errs),
		DemoAutoSeed:         boolean("DEMO_AUTO_SEED", false, &errs),
		BlobBackend:          str("BLOB_BACKEND", "fs"),
		BlobDir:              str("BLOB_DIR", "./var/blobs"),
		BlobMasterKeyID:      str("BLOB_MASTER_KEY_ID", "local-1"),
		MaxUploadBytes:       int64(integer("MAX_UPLOAD_BYTES", 25<<20, &errs)),
		ReviewSLA:            duration("REVIEW_SLA", 7*24*time.Hour, &errs),
		SearchSLA:            duration("SEARCH_SLA", 14*24*time.Hour, &errs),
		SearchExpressSLA:     duration("SEARCH_EXPRESS_SLA", 3*24*time.Hour, &errs),
		DocumentSharing:      SharingMode(str("DOCUMENT_SHARING", string(SharingOff))),
		CatalogOrgKinds:      list("CATALOG_ORG_KINDS", []string{"law_firm", "lender"}),
		BillingPolicy:        str("BILLING_POLICY", "free"),
		CreditsPerUnlock:     int64(integer("CREDITS_PER_UNLOCK", 1, &errs)),
		PaymentProvider:      str("PAYMENT_PROVIDER", ""),
		PaymentWebhookSecret: str("PAYMENT_WEBHOOK_SECRET", ""),
		AnchorInterval:       duration("ANCHOR_INTERVAL", 10*time.Second, &errs),
		AnchorBatchMax:       integer("ANCHOR_BATCH_MAX", 500, &errs),
		AnchorMaxWait:        duration("ANCHOR_MAX_WAIT", 60*time.Second, &errs),
		EmbeddedWorker:       boolean("EMBEDDED_WORKER", false, &errs),
		TrustedProxyHops:     integer("TRUSTED_PROXY_HOPS", 0, &errs),
		CronSecret:           str("CRON_SECRET", ""),
		Fabric: FabricConfig{
			PeerEndpoint: str("FABRIC_PEER_ENDPOINT", "localhost:7051"),
			GatewayPeer:  str("FABRIC_GATEWAY_PEER", "peer0.org1.example.com"),
			TLSCertPath:  str("FABRIC_TLS_CERT", ""),
			MSPID:        str("FABRIC_MSP_ID", "Org1MSP"),
			CertPath:     str("FABRIC_CERT", ""),
			KeyPath:      str("FABRIC_KEY", ""),
			Channel:      str("FABRIC_CHANNEL", "wb-records"),
			Chaincode:    str("FABRIC_CHAINCODE", "recordanchor"),
			StateCode:    str("FABRIC_STATE_CODE", "WB"),
		},
	}
	localEnv := c.Env == "development" || c.Env == "test"
	c.HSTS = boolean("HSTS", !localEnv, &errs)
	c.Auth = AuthConfig{
		Issuer:                     strings.TrimRight(str("AUTH_ISSUER", SupabaseIssuer), "/"),
		Audience:                   str("AUTH_AUDIENCE", "authenticated"),
		JWKSURL:                    str("AUTH_JWKS_URL", ""),
		MFARequired:                boolean("MFA_REQUIRED", !localEnv, &errs),
		TrustMetadataEmailVerified: boolean("AUTH_TRUST_METADATA_EMAIL_VERIFIED", true, &errs),
	}
	if c.Auth.JWKSURL == "" {
		c.Auth.JWKSURL = c.Auth.Issuer + "/.well-known/jwks.json"
	}
	switch c.Env {
	case "development", "test", "preview", "demo", "production":
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be development, test, preview, demo or production, got %q", c.Env))
	}
	for name, raw := range map[string]string{"AUTH_ISSUER": c.Auth.Issuer, "AUTH_JWKS_URL": c.Auth.JWKSURL} {
		u, err := url.Parse(raw)
		plainHTTPAllowed := localEnv && u != nil && u.Scheme == "http"
		if err != nil || u.Host == "" || (u.Scheme != "https" && !plainHTTPAllowed) {
			errs = append(errs, fmt.Errorf("%s must be an https URL", name))
		}
	}
	if c.Env == "production" && !c.Auth.MFARequired {
		errs = append(errs, errors.New("MFA_REQUIRED=false is not allowed in production"))
	}

	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	// MIGRATION_DATABASE_PASSWORD keeps a hand-typed password out of the URL,
	// so it needs no percent-encoding.
	if pw := os.Getenv("MIGRATION_DATABASE_PASSWORD"); pw != "" && c.MigrationDatabaseURL != "" {
		u, err := url.Parse(c.MigrationDatabaseURL)
		if err != nil || u.User == nil {
			errs = append(errs, errors.New("MIGRATION_DATABASE_URL must be a URL with a user when MIGRATION_DATABASE_PASSWORD is set"))
		} else {
			u.User = url.UserPassword(u.User.Username(), pw)
			c.MigrationDatabaseURL = u.String()
		}
	}
	if c.MigrationDatabaseURL == "" && (c.MigrationBaseline != 0 || c.ProvisionAppRole) {
		errs = append(errs, errors.New("MIGRATION_BASELINE and PROVISION_APP_ROLE need MIGRATION_DATABASE_URL"))
	}
	if c.MigrationBaseline < 0 {
		errs = append(errs, errors.New("MIGRATION_BASELINE must not be negative"))
	}
	if c.Env == "production" && c.DemoAutoSeed {
		errs = append(errs, errors.New("DEMO_AUTO_SEED is not allowed in production"))
	}
	switch c.DocumentSharing {
	case SharingOff, SharingCatalog:
	default:
		errs = append(errs, fmt.Errorf("DOCUMENT_SHARING must be off or catalog, got %q", c.DocumentSharing))
	}
	switch c.BillingPolicy {
	case "free", "credits":
	default:
		errs = append(errs, fmt.Errorf("BILLING_POLICY must be free or credits, got %q", c.BillingPolicy))
	}
	if c.CreditsPerUnlock < 0 || c.CreditsPerUnlock > 10_000 {
		errs = append(errs, errors.New("CREDITS_PER_UNLOCK must be between 0 and 10000"))
	}
	switch c.PaymentProvider {
	case "":
	case "stub":
		if c.Env == "production" {
			errs = append(errs, errors.New("PAYMENT_PROVIDER=stub is not allowed in production: it takes no money"))
		}
		if len(c.PaymentWebhookSecret) < 32 {
			errs = append(errs, errors.New("PAYMENT_WEBHOOK_SECRET must be at least 32 characters"))
		}
	default:
		errs = append(errs, fmt.Errorf("PAYMENT_PROVIDER must be empty or stub, got %q", c.PaymentProvider))
	}
	switch c.BlobBackend {
	case "fs", "postgres":
	default:
		errs = append(errs, fmt.Errorf("BLOB_BACKEND must be fs or postgres, got %q", c.BlobBackend))
	}
	if c.CronSecret != "" && len(c.CronSecret) < 32 {
		errs = append(errs, errors.New("CRON_SECRET must be at least 32 characters"))
	}
	loadAnchor(&c, &errs)
	if c.AnchorBatchMax < 1 || c.AnchorBatchMax > 10000 {
		errs = append(errs, errors.New("ANCHOR_BATCH_MAX must be between 1 and 10000"))
	}
	if c.MaxUploadBytes < 1024 || c.MaxUploadBytes > 25<<20 {
		errs = append(errs, errors.New("MAX_UPLOAD_BYTES must be between 1 KiB and 25 MiB"))
	}

	if raw := os.Getenv("BLOB_MASTER_KEY"); raw != "" {
		k, err := base64.StdEncoding.DecodeString(raw)
		if err != nil || len(k) != 32 {
			errs = append(errs, errors.New("BLOB_MASTER_KEY must be 32 bytes, base64-encoded"))
		}
		c.BlobMasterKey = k
	} else if c.Env == "production" {
		errs = append(errs, errors.New("BLOB_MASTER_KEY is required in production"))
	} else {
		// Development only: a fixed, publicly known key. Documents encrypted with
		// it are not protected; the server logs a warning at start-up.
		c.BlobMasterKey = []byte("dev-only-insecure-key-0123456789")
		c.BlobMasterKeyID = "dev-insecure"
	}
	return c, errors.Join(errs...)
}

// defaultAddr honours PORT, which platforms such as Vercel and Cloud Run set
// for the process to listen on; HTTP_ADDR still wins when given.
func defaultAddr() string {
	if p := os.Getenv("PORT"); p != "" {
		return ":" + p
	}
	return ":8080"
}

// IsProduction reports whether the service runs in production mode.
func (c Config) IsProduction() bool { return c.Env == "production" }

func str(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return def
}

func list(key string, def []string) []string {
	v := str(key, "")
	if v == "" {
		return def
	}
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func boolean(key string, def bool, errs *[]error) bool {
	v := str(key, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", key, err))
	}
	return b
}

func integer(key string, def int, errs *[]error) int {
	v := str(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s: %w", key, err))
	}
	return n
}

func duration(key string, def time.Duration, errs *[]error) time.Duration {
	v := str(key, "")
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		*errs = append(*errs, fmt.Errorf("%s: must be a positive duration like 168h", key))
	}
	return d
}
