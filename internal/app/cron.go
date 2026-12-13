package app

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/integrity"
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
	r.Get("/verify", a.cronVerify)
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
		httpx.WriteProblem(w, r, err)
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
				httpx.WriteProblem(w, r, apperr.New(apperr.KindUnavailable, "anchoring failed; see logs"))
				return
			}
			if n == 0 {
				break
			}
			total += n
			batches++
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"backend": a.Cfg.AnchorBackend, "batches": batches, "entries": total})
}

// cronSweep does the daily housekeeping: abandoned uploads, stored objects
// no row references, expired rate-limit windows, invitation emails kept
// past their use, and old declined or spam access requests.
func (a *App) cronSweep(w http.ResponseWriter, r *http.Request) {
	res, err := a.Sweep(r.Context())
	if err != nil {
		a.Log.Error("cron sweep", "err", err)
		httpx.WriteProblem(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// SweepResult counts what a sweep removed.
type SweepResult struct {
	Uploads          int   `json:"uploads"`
	Objects          int   `json:"objects"`
	RateLimitWindows int64 `json:"rateLimitWindows"`
	InvitationEmails int64 `json:"invitationEmails"`
	AccessRequests   int64 `json:"accessRequests"`
}

// Sweep runs every housekeeping step; the first failure stops it, and the
// next run picks up the rest (every step is idempotent).
func (a *App) Sweep(ctx context.Context) (SweepResult, error) {
	var res SweepResult
	var err error
	if res.Uploads, err = a.Uploads.Sweep(ctx); err != nil {
		return res, err
	}
	if res.Objects, err = a.SweepOrphans(ctx, 24*time.Hour); err != nil {
		return res, err
	}
	if res.RateLimitWindows, err = a.Limiter.Cleanup(ctx); err != nil {
		return res, err
	}
	if res.InvitationEmails, err = a.IAM.ScrubLapsedInvitations(ctx); err != nil {
		return res, err
	}
	res.AccessRequests, err = a.IAM.PurgeAccessRequests(ctx)
	return res, err
}

// cronVerify is the nightly integrity check: the chain in Go and SQL and
// every document row re-hashed against the ledger. A failed check answers
// 500 so the scheduler's failure alerting fires.
func (a *App) cronVerify(w http.ResponseWriter, r *http.Request) {
	rep, err := integrity.Run(r.Context(), a.Pool)
	if err != nil {
		a.Log.Error("cron verify", "err", err)
		httpx.WriteProblem(w, r, err)
		return
	}
	status := http.StatusOK
	if !rep.Intact {
		a.Log.Error("integrity check failed", "go_first_bad", rep.Go.FirstBadSeq, "sql_first_bad", rep.SQL.FirstBadSeq,
			"snapshots_mismatched", len(rep.Snapshots.Mismatched))
		status = http.StatusInternalServerError
	}
	httpx.WriteJSON(w, status, rep)
}
