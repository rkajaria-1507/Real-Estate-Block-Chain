// Package testutil gives integration tests a fresh, migrated Postgres
// database and a fully wired App. Tests that need it are skipped unless
// TEST_DATABASE_URL points at a server where the user may CREATE DATABASE
// (CI provides one; locally: docker compose up db).
package testutil

import (
	"bytes"
	"context"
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
	"github.com/rkajaria-1507/real-estate-block-chain/internal/upload"
)

// Config returns a test configuration; adjust fields before calling NewApp.
func Config(t *testing.T) config.Config {
	idp := Provider()
	return config.Config{
		Auth: config.AuthConfig{Issuer: idp.URL, Audience: "authenticated", JWKSURL: idp.JWKSURL(), MFARequired: true},
		// TEST_BLOB_BACKEND=postgres runs the whole suite on PGStore.
		Env: "test", RunMigrations: true, BlobBackend: os.Getenv("TEST_BLOB_BACKEND"), BlobDir: t.TempDir(),
		BlobMasterKey: []byte("0123456789abcdef0123456789abcdef"), BlobMasterKeyID: "test-1",
		MaxUploadBytes: 25 << 20, TrustedProxyHops: 0, ReviewSLA: 7 * 24 * time.Hour,
		SearchSLA: 14 * 24 * time.Hour, SearchExpressSLA: 3 * 24 * time.Hour,
		DocumentSharing: config.SharingOff, CatalogOrgKinds: []string{"law_firm", "lender"},
		BillingPolicy: "free", Anchor: config.AnchorConfig{Witnesses: []string{"simulated"}, LogID: "wb-records/test", CronBudget: 20 * time.Second}, AnchorBatchMax: 500, AnchorMaxWait: 0,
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

// Org creates an organisation and one member in it, returning the
// principal (with an aal2 identity, as a request would carry).
func Org(t *testing.T, a *app.App, kind string, role auth.Role) *auth.Principal {
	t.Helper()
	ctx := context.Background()
	orgID := ids.New()
	code := strings.ToUpper("O_" + strings.ReplaceAll(orgID.String(), "-", "")[20:32])
	if _, err := a.Pool.Exec(ctx, `INSERT INTO registry.organisation (id, kind, legal_name, short_code) VALUES ($1,$2,$3,$4)`,
		orgID, kind, "Org "+code, code); err != nil {
		t.Fatalf("create org: %v", err)
	}
	return Member(t, a, orgID, role)
}

// User adds another member to p's organisation.
func User(t *testing.T, a *app.App, p *auth.Principal, role auth.Role) *auth.Principal {
	t.Helper()
	return Member(t, a, p.OrgID, role)
}

// Member creates a member of org with a fresh identity-provider subject.
func Member(t *testing.T, a *app.App, org uuid.UUID, role auth.Role) *auth.Principal {
	t.Helper()
	ctx := context.Background()
	subject := ids.New().String()
	email := "u" + strings.ReplaceAll(subject, "-", "")[20:32] + "@test.invalid"
	err := db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
		party := ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO pii.party (id, kind, display_name, name_normalised, contact_email)
		                            VALUES ($1,'individual',$2,upper($2),$3)`, party, "Member "+subject[:8], email); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO registry.actor (id, organisation_id, kind, role, external_subject, party_id)
		                        VALUES ($1,$2,'user',$3,$4,$5)`, ids.New(), org, role, subject, party)
		return err
	})
	if err != nil {
		t.Fatalf("create member: %v", err)
	}
	p, err := a.Resolver.Resolve(ctx, &auth.Identity{Subject: subject, Email: email, EmailVerified: true, AAL: "aal2"})
	if err != nil {
		t.Fatalf("resolve member: %v", err)
	}
	return p
}

// Token mints a bearer token for p.
func Token(p *auth.Principal) string {
	return Provider().Token(p.Identity.Subject, TokenOpts{Email: p.Identity.Email})
}

// Upload stages data through the upload service and returns the upload id.
func Upload(t *testing.T, a *app.App, p *auth.Principal, filename string, data []byte) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	u, err := a.Uploads.Create(ctx, p, upload.CreateInput{Filename: filename, Size: int64(len(data))})
	if err != nil {
		t.Fatalf("create upload: %v", err)
	}
	for n := 1; n <= u.PartCount; n++ {
		lo := (n - 1) * upload.PartSize
		hi := min(lo+upload.PartSize, len(data))
		if _, err := a.Uploads.PutPart(ctx, p, u.ID, n, bytes.NewReader(data[lo:hi])); err != nil {
			t.Fatalf("put part %d: %v", n, err)
		}
	}
	if _, err := a.Uploads.Complete(ctx, p, u.ID); err != nil {
		t.Fatalf("complete upload: %v", err)
	}
	return u.ID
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
