package main

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"os"
	"strings"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/seed"
)

// withDemoSeed adds POST /internal/seed-demo, which loads the fictional demo
// data (internal/seed) into an empty database.
//
// It exists for hosts where cmd/seed cannot run, such as Vercel functions,
// and is deliberately hard to switch on: it needs DEMO_SEED_ENDPOINT=true,
// a CRON_SECRET bearer token, and a non-production APP_ENV. Seeding through
// the running service also means documents are encrypted with the deployed
// BLOB_MASTER_KEY, and every write goes through the least-privilege role.
// seed.Run is a no-op once the platform organisation exists; two concurrent
// calls cannot both seed because that organisation is unique.
func withDemoSeed(a *app.App, next http.Handler) http.Handler {
	if os.Getenv("DEMO_SEED_ENDPOINT") != "true" || a.Cfg.CronSecret == "" || a.Cfg.IsProduction() {
		return next
	}
	a.Log.Warn("demo seed endpoint is enabled; turn DEMO_SEED_ENDPOINT off once the database is seeded")
	want := []byte("Bearer " + a.Cfg.CronSecret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/internal/seed-demo" {
			next.ServeHTTP(w, r)
			return
		}
		got := []byte(strings.TrimSpace(r.Header.Get("Authorization")))
		if r.Method != http.MethodPost || subtle.ConstantTimeCompare(got, want) != 1 {
			http.NotFound(w, r)
			return
		}
		password := os.Getenv("SEED_PASSWORD")
		if password == "" {
			password = "demo-password-2026"
		}
		done, err := seed.Run(r.Context(), a, password)
		if err != nil {
			a.Log.Error("demo seed failed", "err", err)
			http.Error(w, "seed failed; see logs", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"seeded": done})
	})
}
