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
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/review"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/searchreq"
)

// App holds the long-lived dependencies.
type App struct {
	Cfg        config.Config
	Log        *slog.Logger
	Pool       *pgxpool.Pool
	Blobs      blob.Store
	Auth       *auth.Service
	Properties *property.Service
	Documents  *documents.Service
	Review     *review.Service
	Search     *searchreq.Service
}

// New opens the database (migrating if configured) and builds services.
func New(ctx context.Context, cfg config.Config, log *slog.Logger) (*App, error) {
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if cfg.RunMigrations {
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
	policy, err := billing.NewRegistry().Get(cfg.BillingPolicy)
	if err != nil {
		return nil, err
	}
	docs := documents.NewService(pool, blobs, policy, documents.Options{
		Sharing: cfg.DocumentSharing, CatalogOrgKinds: cfg.CatalogOrgKinds, MaxUploadBytes: cfg.MaxUploadBytes,
	})
	return &App{
		Cfg: cfg, Log: log, Pool: pool, Blobs: blobs,
		Auth:       auth.NewService(pool, cfg.SessionTTL),
		Properties: property.NewService(pool),
		Documents:  docs,
		Review:     review.NewService(pool, docs, cfg.ReviewSLA),
		Search:     searchreq.NewService(pool, cfg.SearchSLA, cfg.SearchExpressSLA),
	}, nil
}

// Close releases resources.
func (a *App) Close() { a.Pool.Close() }

// Anchorer builds the configured anchoring backend; nil means anchoring is off.
func (a *App) Anchorer() (chain.Anchorer, func(), error) {
	switch a.Cfg.AnchorBackend {
	case "none":
		return nil, func() {}, nil
	case "simulated":
		return chain.NewSimulated(), func() {}, nil
	case "fabric":
		f, err := chain.NewFabric(a.Cfg.Fabric)
		if err != nil {
			return nil, nil, err
		}
		return f, f.Close, nil
	}
	return nil, nil, fmt.Errorf("unknown anchor backend %q", a.Cfg.AnchorBackend)
}

// AnchorWorker builds the anchoring worker, or nil when anchoring is off.
func (a *App) AnchorWorker() (*chain.Worker, func(), error) {
	anc, closeFn, err := a.Anchorer()
	if err != nil || anc == nil {
		return nil, closeFn, err
	}
	w := chain.NewWorker(a.Pool, anc, chain.WorkerOptions{
		State: a.Cfg.Fabric.StateCode, BatchMax: a.Cfg.AnchorBatchMax, MaxWait: a.Cfg.AnchorMaxWait, Interval: a.Cfg.AnchorInterval,
	}, a.Log)
	return w, closeFn, nil
}
