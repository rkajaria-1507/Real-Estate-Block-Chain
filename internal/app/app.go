// Package app wires configuration, storage and services together. Both
// binaries (api, worker) and the integration tests build an App, so the
// wiring is tested along with everything else.
package app

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/billing"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/blob"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/dashboard"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/iam"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ratelimit"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/review"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/searchreq"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/upload"
)

// App holds the long-lived dependencies.
type App struct {
	Cfg        config.Config
	Log        *slog.Logger
	Pool       *pgxpool.Pool
	Blobs      blob.Store
	Verifier   *auth.Verifier
	Resolver   *auth.Resolver
	Limiter    *ratelimit.Limiter
	IAM        *iam.Service
	Uploads    *upload.Service
	Properties *property.Service
	Documents  *documents.Service
	Review     *review.Service
	Search     *searchreq.Service
	Dashboard  *dashboard.Service
	Billing    *billing.Service

	anchoring anchoring // lazily built signer and witnesses (anchor.go)
}

// New opens the database (migrating if configured) and builds services.
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	// With a separate migration URL, migrate first: the serving role may not
	// exist, or may lack grants, until the migrations have run.
	if cfg.RunMigrations && cfg.MigrationDatabaseURL != "" {
		if err := migrateWith(ctx, cfg, log); err != nil {
			return nil, err
		}
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if cfg.RunMigrations && cfg.MigrationDatabaseURL == "" {
		if err := db.Migrate(ctx, pool); err != nil {
			pool.Close()
			return nil, err
		}
	}
	a, err := NewWithPool(cfg, log, pool)
	if err != nil {
		pool.Close()
	}
	return a, err
}

// migrateWith applies migrations over a short-lived pool on the migration URL
// and closes it, so privileged credentials are never held by the serving
// pool. It also baselines and provisions the serving role when configured.
func migrateWith(ctx context.Context, cfg config.Config, log *slog.Logger) error {
	mpool, err := db.Open(ctx, cfg.MigrationDatabaseURL)
	if err != nil {
		return fmt.Errorf("migration database: %w", err)
	}
	defer mpool.Close()
	if err := db.Baseline(ctx, mpool, int64(cfg.MigrationBaseline)); err != nil {
		return fmt.Errorf("baseline: %w", err)
	}
	if err := db.Migrate(ctx, mpool); err != nil {
		return err
	}
	if cfg.ProvisionAppRole {
		role, err := db.ProvisionLoginRole(ctx, mpool, cfg.DatabaseURL, "registry_app")
		if err != nil {
			return fmt.Errorf("provision serving role: %w", err)
		}
		log.Info("serving role provisioned", "role", role)
	}
	return nil
}

// NewWithPool builds services on an existing pool (tests).
func NewWithPool(cfg config.Config, log *slog.Logger, pool *pgxpool.Pool) (*App, error) {
	if cfg.BlobMasterKeyID == "dev-insecure" {
		log.Warn("BLOB_MASTER_KEY not set: documents are encrypted with a publicly known development key")
	}
	var blobs blob.Store
	var err error
	switch cfg.BlobBackend {
	case "postgres":
		blobs, err = blob.NewPGStore(pool, cfg.BlobMasterKey, cfg.BlobMasterKeyID)
	default:
		blobs, err = blob.NewFSStore(cfg.BlobDir, cfg.BlobMasterKey, cfg.BlobMasterKeyID)
	}
	if err != nil {
		return nil, err
	}
	policy, err := billing.NewRegistry(billing.Credits{PerUnlock: cfg.CreditsPerUnlock}).Get(cfg.BillingPolicy)
	if err != nil {
		return nil, err
	}
	provider, err := billing.NewProvider(cfg.PaymentProvider, cfg.PaymentWebhookSecret)
	if err != nil {
		return nil, err
	}
	verifier, err := auth.NewVerifier(auth.VerifierConfig{
		Issuer: cfg.Auth.Issuer, Audience: cfg.Auth.Audience, JWKSURL: cfg.Auth.JWKSURL,
		TrustMetadataEmailVerified: cfg.Auth.TrustMetadataEmailVerified, Logger: log,
	})
	if err != nil {
		return nil, err
	}
	uploads, err := upload.NewService(pool, blobs, cfg.BlobMasterKey, cfg.BlobMasterKeyID, cfg.MaxUploadBytes)
	if err != nil {
		return nil, err
	}
	docs := documents.NewService(pool, blobs, policy, documents.Options{
		Sharing: cfg.DocumentSharing, CatalogOrgKinds: cfg.CatalogOrgKinds,
	})
	return &App{
		Cfg: cfg, Log: log, Pool: pool, Blobs: blobs,
		Verifier:   verifier,
		Resolver:   auth.NewResolver(pool, cfg.Auth.MFARequired),
		Limiter:    ratelimit.New(pool),
		IAM:        iam.NewService(pool),
		Uploads:    uploads,
		Properties: property.NewService(pool, cfg.DocumentSharing == config.SharingCatalog, cfg.CatalogOrgKinds),
		Documents:  docs,
		Review:     review.NewService(pool, docs, cfg.ReviewSLA),
		Search:     searchreq.NewService(pool, cfg.SearchSLA, cfg.SearchExpressSLA),
		Dashboard:  dashboard.NewService(pool, docs),
		Billing:    billing.NewService(pool, provider, policy.Name(), log),
	}, nil
}

// Close releases resources.
func (a *App) Close() {
	a.closeAnchoring()
	a.Pool.Close()
}
