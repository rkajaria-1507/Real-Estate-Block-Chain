package httpapi

import (
	"net/http"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/iam"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/publicapi"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ratelimit"
)

func (h *API) publicCheck(w http.ResponseWriter, r *http.Request) error {
	if err := h.limitIP(r, ratelimit.PublicCheck); err != nil {
		return err
	}
	var in struct {
		SHA256 string `json:"sha256"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 1<<10, false); err != nil {
		return err
	}
	res, err := publicapi.Check(r.Context(), h.a.Pool, in.SHA256)
	if err != nil {
		return err
	}
	return ok(w, res)
}

func (h *API) publicLedgerHead(w http.ResponseWriter, r *http.Request) error {
	if err := h.limitIP(r, ratelimit.PublicRead); err != nil {
		return err
	}
	res, err := publicapi.LedgerHead(r.Context(), h.a.Pool)
	if err != nil {
		return err
	}
	return ok(w, res)
}

func (h *API) lookupInvitation(w http.ResponseWriter, r *http.Request) error {
	if err := h.limitIP(r, ratelimit.InvitationLookup); err != nil {
		return err
	}
	res, err := h.a.IAM.LookupInvitation(r.Context(), r.URL.Query().Get("token"))
	if err != nil {
		return err
	}
	return ok(w, res)
}

func (h *API) createAccessRequest(w http.ResponseWriter, r *http.Request) error {
	if err := h.limitIP(r, ratelimit.AccessRequest); err != nil {
		return err
	}
	var in iam.AccessRequestInput
	if err := httpx.DecodeJSON(w, r, &in, 8<<10, false); err != nil {
		return err
	}
	if err := h.a.IAM.CreateAccessRequest(r.Context(), in); err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusAccepted, map[string]bool{"received": true})
	return nil
}
