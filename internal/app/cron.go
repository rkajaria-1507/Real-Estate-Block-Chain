package app

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/billing"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/integrity"
)

// Scheduled jobs for hosts that cannot run a long-lived worker process
// (Vercel functions). A scheduler (Supabase pg_cron + pg_net every 10
// minutes, Vercel Cron daily as a fallback, or plain cron with curl) calls
// these with "Authorization: Bearer $CRON_SECRET". Where a worker process
// can run, cmd/worker anchors continuously instead.

func (a *App) cronRoutes(r chi.Router) {
	r.Use(a.requireCronSecret)
	// GET for Vercel Cron, POST for Supabase pg_net (deploy/supabase/cron.sql).
	r.Get("/anchor", a.cronAnchor)
	r.Post("/anchor", a.cronAnchor)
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

// cronAnchor builds checkpoints and drives witnesses for one bounded run
// (ANCHOR_CRON_BUDGET, 50 s by default); the next call picks up the rest.
// The work is detached from the request: a scheduler that gives up on the
// HTTP call (pg_net times out) must not abort a run half-way, although
// every step is safe to abort.
func (a *App) cronAnchor(w http.ResponseWriter, r *http.Request) {
	a.OIDCTokens().Set(r.Header.Get("x-vercel-oidc-token"))
	budget := a.Cfg.Anchor.CronBudget
	if budget <= 0 {
		budget = 50 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), budget+leaseGrace)
	defer cancel()
	worker, err := a.AnchorWorker(ctx)
	if err != nil {
		a.Log.Error("cron anchor: anchoring is misconfigured", "err", a.Redactor().Redact(err), "alert", true)
		httpx.WriteProblem(w, r, apperr.New(apperr.KindUnavailable, "anchoring is misconfigured; see logs"))
		return
	}
	if worker == nil {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"witnesses": []string{}, "off": true})
		return
	}
	res, err := worker.Run(ctx, budget)
	if err != nil {
		a.Log.Error("cron anchor: run failed", "err", a.Redactor().Redact(err), "result", res,
			"alert", errors.Is(err, chain.ErrConflict))
		httpx.WriteProblem(w, r, apperr.New(apperr.KindUnavailable, "anchoring failed; see logs"))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"witnesses": worker.Methods(), "result": res})
}

// leaseGrace lets the last external call of a run finish after its budget.
const leaseGrace = 30 * time.Second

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
			"snapshots_mismatched", len(rep.Snapshots.Mismatched),
			"checkpoint_first_bad", rep.Checkpoints.FirstBadFromSeq, "checkpoint_reason", rep.Checkpoints.Reason, "alert", true)
		status = http.StatusInternalServerError
	}
	// Credit balances are money-like: a balance that differs from its
	// entries is an alert in its own right, whatever the ledger says.
	bad, err := billing.Reconcile(r.Context(), a.Pool)
	if err != nil {
		a.Log.Error("cron verify: credit reconciliation failed", "err", err)
		httpx.WriteProblem(w, r, err)
		return
	}
	if len(bad) > 0 {
		a.Log.Error("credit balances do not reconcile", "accounts", len(bad), "first", bad[0], "alert", true)
		status = http.StatusInternalServerError
	}
	httpx.WriteJSON(w, status, struct {
		integrity.Report
		CreditDiscrepancies []billing.Discrepancy `json:"creditDiscrepancies"`
	}{rep, append([]billing.Discrepancy{}, bad...)})
}
