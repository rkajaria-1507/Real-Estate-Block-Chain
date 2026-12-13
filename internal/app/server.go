package app

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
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
	var lastSeq, anchoredTo int64
	var oldestUnanchored *time.Time
	err := a.Pool.QueryRow(r.Context(), `
		SELECT h.last_seq,
		       COALESCE((SELECT max(to_seq) FROM ledger.anchor WHERE status = 'confirmed'), 0),
		       (SELECT min(e.recorded_at) FROM ledger.entry e
		         WHERE e.seq > COALESCE((SELECT max(to_seq) FROM ledger.anchor WHERE status = 'confirmed'), 0))
		  FROM ledger.head h WHERE h.id = 1`).Scan(&lastSeq, &anchoredTo, &oldestUnanchored)
	if err != nil {
		httpx.WriteProblem(w, r, apperr.New(apperr.KindUnavailable, "database unavailable"))
		return
	}
	lag := 0.0
	if oldestUnanchored != nil && a.Cfg.AnchorBackend != "none" {
		lag = time.Since(*oldestUnanchored).Seconds()
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"status": "ok", "ledgerSeq": lastSeq, "anchoredTo": anchoredTo, "anchorLagSeconds": int64(lag),
	})
}
