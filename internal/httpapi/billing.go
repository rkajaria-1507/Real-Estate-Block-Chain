package httpapi

import (
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/billing"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ratelimit"
)

func (h *API) billingRoutes(r chi.Router) {
	r.Get("/billing/packs", h.h(h.listPacks))
	r.Put("/billing/packs/{code}", h.h(h.putPack))
	r.Get("/organisations/{orgId}/credits", h.h(h.creditAccount))
	r.Get("/organisations/{orgId}/credits/entries", h.h(h.creditEntries))
	r.Post("/organisations/{orgId}/credits/entries", h.h(h.adjustCredits))
	r.Get("/organisations/{orgId}/credits/purchases", h.h(h.listPurchases))
	r.Post("/organisations/{orgId}/credits/purchases", h.h(h.createPurchase))
}

// idempotencyKey reads the required header.
func idempotencyKey(r *http.Request) (string, error) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 200 {
		return "", apperr.Invalid("send an Idempotency-Key header (8 to 200 characters) so a retry cannot repeat the change").
			WithCode("idempotency_key_required")
	}
	return key, nil
}

func (h *API) creditAccount(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	a, err := h.a.Billing.Account(r.Context(), principal(r), org)
	if err != nil {
		return err
	}
	return ok(w, a)
}

func (h *API) creditEntries(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Billing.Entries(r.Context(), principal(r), org, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) adjustCredits(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	key, err := idempotencyKey(r)
	if err != nil {
		return err
	}
	var in billing.AdjustInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	e, replayed, err := h.a.Billing.Adjust(r.Context(), principal(r), org, in, key)
	if err != nil {
		return err
	}
	return created(w, "", replayed, e)
}

func (h *API) listPacks(w http.ResponseWriter, r *http.Request) error {
	l, err := h.a.Billing.Packs(r.Context(), principal(r))
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"items": l})
}

func (h *API) putPack(w http.ResponseWriter, r *http.Request) error {
	var in billing.PackInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	k, err := h.a.Billing.PutPack(r.Context(), principal(r), chi.URLParam(r, "code"), in)
	if err != nil {
		return err
	}
	return ok(w, k)
}

func (h *API) listPurchases(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Billing.Purchases(r.Context(), principal(r), org, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) createPurchase(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	p := principal(r)
	if err := h.a.Limiter.Allow(r.Context(), ratelimit.PurchaseCreate, p.ActorID.String()); err != nil {
		return err
	}
	key, err := idempotencyKey(r)
	if err != nil {
		return err
	}
	var in struct {
		PackCode string `json:"packCode"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	k, replayed, err := h.a.Billing.CreatePurchase(r.Context(), p, org, in.PackCode, key)
	if err != nil {
		return err
	}
	return created(w, "", replayed, k)
}

// paymentWebhook receives a payment provider's delivery. It is outside the
// bearer-token group on purpose: the provider authenticates with a signature
// over the exact bytes, checked by the provider adapter, so the body is read
// raw (bounded) and never re-encoded.
func (h *API) paymentWebhook(w http.ResponseWriter, r *http.Request) error {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		return apperr.TooLarge("webhook body is too large")
	}
	res, err := h.a.Billing.HandleWebhook(r.Context(), chi.URLParam(r, "provider"), r.Header, body)
	if err != nil {
		return err
	}
	return ok(w, res)
}
