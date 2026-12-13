package app

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
)

// Handler assembles the HTTP surface: health, scheduled jobs and the JSON
// API. There is no HTML here: the web app is a separate deployment that
// calls /api/v1 with the user's identity-provider token. The api package
// imports app, so it is passed in to avoid a cycle.
func (a *App) Handler(api http.Handler) http.Handler {
	r := chi.NewRouter()
	r.Use(httpx.Logging(a.Log))
	r.Use(httpx.APIHeaders(a.Cfg.HSTS))
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/readyz", a.ready)
	r.Get("/.well-known/ledger-keys.json", a.ledgerKeys)
	if a.Cfg.CronSecret != "" {
		r.Route("/internal/cron", a.cronRoutes)
	}
	r.Mount("/api/v1", api)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteProblem(w, r, apperr.NotFound("no such endpoint"))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteProblem(w, r, apperr.New(apperr.KindMethodNotAllowed, "method not allowed"))
	})
	return r
}

// ready reports database reachability and anchoring lag, so a load balancer
// stops sending traffic to an instance that cannot reach Postgres and an
// operator can alert on anchors falling behind (doc 01 s7).
func (a *App) ready(w http.ResponseWriter, r *http.Request) {
	var lastSeq int64
	if err := a.Pool.QueryRow(r.Context(), `SELECT last_seq FROM ledger.head WHERE id = 1`).Scan(&lastSeq); err != nil {
		httpx.WriteProblem(w, r, apperr.New(apperr.KindUnavailable, "database unavailable"))
		return
	}
	anchoredTo, err := chain.WitnessedTo(r.Context(), a.Pool)
	if err != nil {
		httpx.WriteProblem(w, r, apperr.New(apperr.KindUnavailable, "database unavailable"))
		return
	}
	lag := 0.0
	if anchoredTo < lastSeq && !a.Cfg.Anchor.Off {
		var oldest time.Time
		if err := a.Pool.QueryRow(r.Context(), `SELECT recorded_at FROM ledger.entry WHERE seq = $1`, anchoredTo+1).Scan(&oldest); err == nil {
			lag = time.Since(oldest).Seconds()
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "ledgerSeq": lastSeq, "anchoredTo": anchoredTo, "anchorLagSeconds": int64(lag),
	})
}

// ledgerKeys publishes every key that has signed checkpoints and the EVM
// submitter accounts, so anyone can check a proof bundle (spec s2, s5).
// Public keys only; cacheable; readable cross-origin by browser verifiers.
func (a *App) ledgerKeys(w http.ResponseWriter, r *http.Request) {
	k, err := a.LedgerKeys(r.Context())
	if err != nil {
		a.Log.Error("ledger keys", "err", err)
		httpx.WriteProblem(w, r, apperr.New(apperr.KindUnavailable, "keys unavailable"))
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	httpx.WriteJSON(w, http.StatusOK, k)
}
