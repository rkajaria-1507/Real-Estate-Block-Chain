package integration

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/blob"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/testutil"
)

func TestPGStoreRoundTripTamperAndSwap(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	s, err := blob.NewPGStore(a.Pool, bytes.Repeat([]byte{9}, 32), "k1")
	if err != nil {
		t.Fatal(err)
	}
	k1, k2 := "obj/"+ids.New().String(), "obj/"+ids.New().String()
	for i, k := range []string{k1, k2} {
		if _, err := s.Put(ctx, k, bytes.NewReader(testutil.PDF(string(rune('a'+i)))), 1<<20); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Put(ctx, k1, bytes.NewReader(testutil.PDF("again")), 1<<20); err == nil {
		t.Fatal("an existing key must not be overwritten")
	}
	got, err := s.Get(ctx, k1)
	if err != nil || !bytes.Equal(got, testutil.PDF("a")) {
		t.Fatalf("round trip: %v", err)
	}
	var raw []byte
	if err := a.Pool.QueryRow(ctx, `SELECT sealed FROM blobstore.object WHERE key = $1`, k1).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("test document")) {
		t.Fatal("content must be encrypted at rest")
	}
	// Whoever can write the table must not be able to swap two documents.
	if _, err := a.Pool.Exec(ctx, `UPDATE blobstore.object SET sealed = (SELECT sealed FROM blobstore.object WHERE key = $2) WHERE key = $1`, k1, k2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, k1); err == nil {
		t.Fatal("a swapped object must not decrypt under another key")
	}
	var seen []string
	if err := s.Walk(ctx, func(k string, _ time.Time) error { seen = append(seen, k); return nil }); err != nil || len(seen) != 2 {
		t.Fatalf("walk = %v, %v", seen, err)
	}
	if err := s.Delete(ctx, k2); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, k2); err == nil {
		t.Fatal("deleted object must be gone")
	}
	if err := s.Delete(ctx, k2); err != nil {
		t.Fatalf("deleting a missing object is not an error: %v", err)
	}
}

func TestAnchorLeaseExcludesSecondWorkerAndExpires(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	if err := db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
		_, err := ledger.Append(ctx, tx, "test", ids.New(), "recorded", map[string]any{}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w := worker(t, a, 100, chain.NewSimulated())

	// Someone else holds a live lease: this worker must stand aside.
	if _, err := a.Pool.Exec(ctx, `UPDATE ledger.worker_lease SET holder = gen_random_uuid(), expires_at = now() + interval '1 minute' WHERE name = 'anchor'`); err != nil {
		t.Fatal(err)
	}
	if res, err := w.Run(ctx, time.Second); err != nil || !res.Busy || res.Checkpoints != 0 {
		t.Fatalf("run under a foreign lease = %+v, %v; want busy", res, err)
	}
	// The holder died: once the lease expires the work is picked up.
	if _, err := a.Pool.Exec(ctx, `UPDATE ledger.worker_lease SET expires_at = now() - interval '1 second' WHERE name = 'anchor'`); err != nil {
		t.Fatal(err)
	}
	if res, err := w.Run(ctx, time.Second); err != nil || res.Entries != 1 {
		t.Fatalf("run after expiry = %+v, %v; want 1 entry", res, err)
	}
	// and the lease is released for the next run
	var free bool
	if err := a.Pool.QueryRow(ctx, `SELECT expires_at < now() FROM ledger.worker_lease WHERE name = 'anchor'`).Scan(&free); err != nil || !free {
		t.Fatalf("lease not released: %v", err)
	}
}

func TestCronEndpointsNeedTheSecret(t *testing.T) {
	cfg := testutil.Config(t)
	cfg.CronSecret = strings.Repeat("s", 40)
	a := testutil.NewApp(t, cfg)
	h := a.Handler(http.NotFoundHandler())
	call := func(auth string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodGet, "/internal/cron/anchor", nil)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	if rec := call(""); rec.Code != http.StatusNotFound {
		t.Fatalf("no secret: %d", rec.Code)
	}
	if rec := call("Bearer wrong"); rec.Code != http.StatusNotFound {
		t.Fatalf("wrong secret: %d", rec.Code)
	}
	if rec := call("Bearer " + cfg.CronSecret); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"witnesses":["simulated"]`) {
		t.Fatalf("right secret: %d %s", rec.Code, rec.Body)
	}
}

func TestBaselineNoOpOnceVersionedAndProvisionLoginRole(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()

	// A second start migrates again. The test role is named like the
	// registry schema, which goose once mistook for a fresh database.
	if err := db.Migrate(ctx, a.Pool); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var tables int
	if err := a.Pool.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE tablename = 'goose_db_version'`).Scan(&tables); err != nil || tables != 1 {
		t.Fatalf("goose version tables = %d (%v), want 1", tables, err)
	}

	var before int
	if err := a.Pool.QueryRow(ctx, `SELECT count(*) FROM goose_db_version`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	if err := db.Baseline(ctx, a.Pool, 2); err != nil {
		t.Fatal(err)
	}
	var after int
	if err := a.Pool.QueryRow(ctx, `SELECT count(*) FROM goose_db_version`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("baseline must not touch a versioned database: %d -> %d rows", before, after)
	}
	if err := db.Baseline(ctx, a.Pool, 9999); err == nil {
		t.Fatal("a baseline past the newest migration must be refused")
	}

	role := "t_svc_" + strings.ReplaceAll(ids.New().String(), "-", "")[:12]
	t.Cleanup(func() {
		_, _ = a.Pool.Exec(context.Background(), `SELECT 1`) // keep pool alive for the drop below
		_, _ = a.Pool.Exec(context.Background(), `DROP ROLE IF EXISTS `+pgx.Identifier{role}.Sanitize())
	})
	u, err := url.Parse(a.Cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	// A Supavisor-style "role.ref" user and a password that needs quoting.
	for _, pw := range []string{`o'ne"pw`, "two-pw"} {
		u.User = url.UserPassword(role+".projref", pw)
		got, err := db.ProvisionLoginRole(ctx, a.Pool, u.String(), "registry_app")
		if err != nil {
			t.Fatal(err)
		}
		if got != role {
			t.Fatalf("role = %q, want %q", got, role)
		}
		login := *u
		login.User = url.UserPassword(role, pw)
		conn, err := pgx.Connect(ctx, login.String())
		if err != nil {
			t.Fatalf("login with provisioned password: %v", err)
		}
		var n int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM registry.organisation`).Scan(&n); err != nil {
			t.Fatalf("serving role must read registry tables: %v", err)
		}
		if _, err := conn.Exec(ctx, `CREATE TABLE registry.nope (x int)`); err == nil {
			t.Fatal("serving role must not run DDL")
		}
		conn.Close(ctx)
	}

	// A cold start whose serving URL already logs in must not re-password the
	// role: a new SCRAM verifier breaks pooled logins of other live instances.
	plain := *u
	plain.User = url.UserPassword(role, "two-pw")
	verifier := func() string {
		var v string
		if err := a.Pool.QueryRow(ctx, `SELECT rolpassword FROM pg_authid WHERE rolname = $1`, role).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	v1 := verifier()
	if _, err := db.ProvisionLoginRole(ctx, a.Pool, plain.String(), "registry_app"); err != nil {
		t.Fatal(err)
	}
	if v2 := verifier(); v2 != v1 {
		t.Fatal("provisioning with the current password must not rewrite the verifier")
	}
	plain.User = url.UserPassword(role, "three-pw")
	if _, err := db.ProvisionLoginRole(ctx, a.Pool, plain.String(), "registry_app"); err != nil {
		t.Fatal(err)
	}
	if v3 := verifier(); v3 == v1 {
		t.Fatal("a changed password must be applied")
	}
}
