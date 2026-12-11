// Package testutil gives integration tests a fresh, migrated Postgres
// database and a fully wired App. Tests that need it are skipped unless
// TEST_DATABASE_URL points at a server where the user may CREATE DATABASE
// (CI provides one; locally: docker compose up db).
package testutil

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// Config returns a test configuration; adjust fields before calling NewApp.
func Config(t *testing.T) config.Config {
	return config.Config{
		// TEST_BLOB_BACKEND=postgres runs the whole suite on PGStore.
		Env: "test", RunMigrations: true, BlobBackend: os.Getenv("TEST_BLOB_BACKEND"), BlobDir: t.TempDir(),
		BlobMasterKey: []byte("0123456789abcdef0123456789abcdef"), BlobMasterKeyID: "test-1",
		SessionTTL: time.Hour, MaxUploadBytes: 5 << 20, ReviewSLA: 7 * 24 * time.Hour,
		SearchSLA: 14 * 24 * time.Hour, SearchExpressSLA: 3 * 24 * time.Hour,
		DocumentSharing: config.SharingOff, CatalogOrgKinds: []string{"law_firm", "lender"},
		BillingPolicy: "free", AnchorBackend: "simulated", AnchorBatchMax: 500, AnchorMaxWait: 0,
		AnchorInterval: time.Second, Fabric: config.FabricConfig{StateCode: "WB"},
	}
}

// NewApp creates a fresh database, migrates it and returns a wired App.
func NewApp(t *testing.T, cfg config.Config) *app.App {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set; skipping integration test")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	name := "t_" + strings.ReplaceAll(ids.New().String(), "-", "")[:24]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	cfg.DatabaseURL = u.String()
	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(ctx, pool); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	a, err := app.NewWithPool(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), pool)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// Org creates an organisation and one user in it, returning the principal.
func Org(t *testing.T, a *app.App, kind string, role auth.Role) *auth.Principal {
	t.Helper()
	ctx := context.Background()
	orgID := ids.New()
	code := strings.ToUpper("O_" + strings.ReplaceAll(orgID.String(), "-", "")[20:32])
	var actorID = ids.New()
	email := fmt.Sprintf("u%s@test.local", strings.ReplaceAll(orgID.String(), "-", "")[20:32])
	err := db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `INSERT INTO registry.organisation (id, kind, legal_name, short_code) VALUES ($1,$2,$3,$4)`,
			orgID, kind, "Org "+code, code); err != nil {
			return err
		}
		var err error
		actorID, err = auth.CreateUser(ctx, tx, orgID, role, "User "+code, email, "correct horse battery")
		return err
	})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	return &auth.Principal{ActorID: actorID, OrgID: orgID, OrgKind: kind, OrgName: "Org " + code, Role: role, Email: email}
}

// User adds another user to p's organisation.
func User(t *testing.T, a *app.App, p *auth.Principal, role auth.Role) *auth.Principal {
	t.Helper()
	ctx := context.Background()
	email := "x" + strings.ReplaceAll(ids.New().String(), "-", "")[20:32] + "@test.local"
	var actorID = ids.New()
	err := db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
		var err error
		actorID, err = auth.CreateUser(ctx, tx, p.OrgID, role, "Another", email, "correct horse battery")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	q := *p
	q.ActorID, q.Role, q.Email = actorID, role, email
	return &q
}

// Areas creates a ward (under a municipality) and a mouza for tests.
func Areas(t *testing.T, a *app.App) (ward, mouza uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	var district uuid.UUID
	if err := a.Pool.QueryRow(ctx, `SELECT id FROM registry.admin_area WHERE level = 'district' AND name = 'Kolkata'`).Scan(&district); err != nil {
		t.Fatal(err)
	}
	muni, block := ids.New(), ids.New()
	ward, mouza = ids.New(), ids.New()
	for _, q := range []struct {
		id, parent  uuid.UUID
		level, name string
		jl          any
	}{
		{muni, district, "municipality", "Test Municipality", nil},
		{ward, muni, "ward", "Test Ward", nil},
		{block, district, "block", "Test Block", nil},
		{mouza, block, "mouza", "Test Mouza", "1"},
	} {
		if _, err := a.Pool.Exec(ctx, `INSERT INTO registry.admin_area (id, parent_id, level, name, jl_no) VALUES ($1,$2,$3,$4,$5)`,
			q.id, q.parent, q.level, q.name, q.jl); err != nil {
			t.Fatal(err)
		}
	}
	return ward, mouza
}

// PDF returns distinct bytes that sniff as a PDF.
func PDF(tag string) []byte { return []byte("%PDF-1.4\n% test document " + tag + "\n%%EOF\n") }
