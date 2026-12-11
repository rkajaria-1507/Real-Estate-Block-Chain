package app

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

// Scheduled jobs for hosts that cannot run a long-lived worker process
// (Vercel functions). A scheduler (Vercel Cron, Cloud Scheduler, plain cron
// with curl) calls these with "Authorization: Bearer $CRON_SECRET". Where a
// worker process can run, prefer cmd/worker: it anchors within seconds
// instead of once per schedule tick.

// cronBudget keeps a run well inside the platform's function time limit.
const cronBudget = 25 * time.Second

func (a *App) cronRoutes(r chi.Router) {
	r.Use(a.requireCronSecret)
	r.Get("/anchor", a.cronAnchor)
	r.Get("/sweep", a.cronSweep)
}

func (a *App) requireCronSecret(next http.Handler) http.Handler {
	want := []byte("Bearer " + a.Cfg.CronSecret)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(strings.TrimSpace(r.Header.Get("Authorization")))
		if subtle.ConstantTimeCompare(got, want) != 1 {
			http.NotFound(w, r) // do not advertise the endpoint
			return
		}
		next.ServeHTTP(w, r)
	})
}

// cronAnchor anchors pending ledger entries in batches until none are left
// or the time budget runs out; the next run picks up the rest.
func (a *App) cronAnchor(w http.ResponseWriter, r *http.Request) {
	worker, closeFn, err := a.AnchorWorker()
	if err != nil {
		a.Log.Error("cron anchor: build worker", "err", err)
		http.Error(w, "anchoring unavailable", http.StatusInternalServerError)
		return
	}
	defer closeFn()
	total, batches := 0, 0
	if worker != nil {
		deadline := time.Now().Add(cronBudget)
		for time.Now().Before(deadline) {
			n, err := worker.Tick(r.Context())
			if err != nil {
				a.Log.Error("cron anchor: tick", "err", err, "anchored", total)
				http.Error(w, "anchoring failed; see logs", http.StatusBadGateway)
				return
			}
			if n == 0 {
				break
			}
			total += n
			batches++
		}
	}
	writeJSON(w, map[string]any{"backend": a.Cfg.AnchorBackend, "batches": batches, "entries": total})
}

// cronSweep removes stored objects no row references (see SweepOrphans).
func (a *App) cronSweep(w http.ResponseWriter, r *http.Request) {
	n, err := a.SweepOrphans(r.Context(), 24*time.Hour)
	if err != nil {
		a.Log.Error("cron sweep", "err", err, "deleted", n)
		http.Error(w, "sweep failed; see logs", http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"deleted": n})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
