package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/integrity"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/proof"
)

func (h *API) ledgerRoutes(r chi.Router) {
	r.Group(func(r chi.Router) {
		r.Use(h.require(auth.PermLedgerView))
		r.Get("/ledger/head", h.h(h.ledgerHead))
		r.Get("/ledger/verify", h.h(h.ledgerVerify))
		r.Get("/ledger/entries", h.h(h.ledgerEntries))
		r.Get("/ledger/entries/{seq}", h.h(h.ledgerEntry))
		r.Get("/ledger/entries/{seq}/proof", h.h(h.ledgerProof))
		r.Get("/ledger/checkpoints", h.h(h.checkpoints))
	})
}

// require refuses callers without perm before the handler runs.
func (h *API) require(perm auth.Permission) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return h.h(func(w http.ResponseWriter, r *http.Request) error {
			if err := principal(r).Require(perm); err != nil {
				return err
			}
			next.ServeHTTP(w, r)
			return nil
		})
	}
}

func (h *API) ledgerHead(w http.ResponseWriter, r *http.Request) error {
	hd, err := proof.GetHead(r.Context(), h.a.Pool)
	if err != nil {
		return err
	}
	return ok(w, hd)
}

func (h *API) ledgerVerify(w http.ResponseWriter, r *http.Request) error {
	rep, err := integrity.Run(r.Context(), h.a.Pool)
	if err != nil {
		return err
	}
	return ok(w, rep)
}

func (h *API) ledgerEntries(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	var entityID *uuid.UUID
	if v := r.URL.Query().Get("entityId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return apperr.BadRequest("entityId must be a UUID")
		}
		entityID = &id
	}
	l, err := proof.Entries(r.Context(), h.a.Pool, r.URL.Query().Get("entityType"), entityID, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) ledgerEntry(w http.ResponseWriter, r *http.Request) error {
	seq, err := seqParam(r)
	if err != nil {
		return err
	}
	e, err := proof.GetEntry(r.Context(), h.a.Pool, seq)
	if err != nil {
		return err
	}
	return ok(w, e)
}

func (h *API) ledgerProof(w http.ResponseWriter, r *http.Request) error {
	seq, err := seqParam(r)
	if err != nil {
		return err
	}
	p, err := proof.ProveEntry(r.Context(), h.a.Pool, seq)
	if err != nil {
		return err
	}
	return ok(w, p)
}

func (h *API) checkpoints(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := proof.Checkpoints(r.Context(), h.a.Pool, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}
