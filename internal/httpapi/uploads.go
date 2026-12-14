package httpapi

import (
	"mime"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ratelimit"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/upload"
)

// Uploads are chunked so every request stays well under serverless body
// limits (Vercel: 4.5 MB): the client sends 4 MiB parts, then completes.
func (h *API) uploadRoutes(r chi.Router) {
	r.Post("/uploads", h.h(h.createUpload))
	r.Get("/uploads/{id}", h.h(h.getUpload))
	r.Delete("/uploads/{id}", h.h(h.abortUpload))
	r.Put("/uploads/{id}/parts/{partNumber}", h.h(h.putPart))
	r.Post("/uploads/{id}/complete", h.h(h.completeUpload))
}

func (h *API) createUpload(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	if err := h.a.Limiter.Allow(r.Context(), ratelimit.UploadCreate, p.ActorID.String()); err != nil {
		return err
	}
	var in upload.CreateInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	u, err := h.a.Uploads.Create(r.Context(), p, in)
	if err != nil {
		return err
	}
	return created(w, "/uploads/"+u.ID.String(), false, u)
}

func (h *API) getUpload(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	u, err := h.a.Uploads.Get(r.Context(), principal(r), id)
	if err != nil {
		return err
	}
	return ok(w, u)
}

func (h *API) abortUpload(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := h.a.Uploads.Abort(r.Context(), principal(r), id); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (h *API) putPart(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	id, err := pathID(r)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(chi.URLParam(r, "partNumber"))
	if err != nil || n < 1 || n > 10000 {
		return apperr.NotFound("no such part")
	}
	if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mt != "application/octet-stream" {
		return apperr.UnsupportedMedia("send the part as application/octet-stream")
	}
	if r.ContentLength > upload.PartSize {
		return apperr.TooLarge("a part is at most %d bytes", upload.PartSize)
	}
	if err := h.a.Limiter.Allow(r.Context(), ratelimit.UploadPart, p.ActorID.String()); err != nil {
		return err
	}
	r.Body = http.MaxBytesReader(w, r.Body, upload.PartSize+1) // the service answers 413 past PartSize
	part, err := h.a.Uploads.PutPart(r.Context(), p, id, n, r.Body)
	if err != nil {
		return err
	}
	httpx.WriteJSON(w, http.StatusOK, part)
	return nil
}

func (h *API) completeUpload(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	u, err := h.a.Uploads.Complete(r.Context(), principal(r), id)
	if err != nil {
		return err
	}
	return ok(w, u)
}
