package httpapi

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/dates"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/proof"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
)

func (h *API) catalogRoutes(r chi.Router) {
	r.Get("/localities", h.h(h.localities))
	r.Get("/identifier-schemes", h.h(h.schemes))
	r.Get("/source-systems", h.h(h.sourceSystems))
	r.Get("/properties", h.h(h.listProperties))
	r.Post("/properties", h.h(h.createProperty))
	r.Get("/properties/{id}", h.h(h.getProperty))
	r.Get("/properties/{id}/documents", h.h(h.propertyDocuments))
	r.Post("/properties/{id}/sourced-documents", h.h(h.ingestSourced))
}

func (h *API) documentRoutes(r chi.Router) {
	r.Get("/documents", h.h(h.library))
	r.Get("/documents/{id}", h.h(h.getDocument))
	r.Get("/documents/{id}/quote", h.h(h.quote))
	r.Post("/documents/{id}/unlock", h.h(h.unlock))
	r.Get("/documents/{id}/download", h.h(h.download))
	r.Get("/documents/{id}/access-log", h.h(h.accessLog))
}

func (h *API) localities(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Properties.Localities(r.Context(), r.URL.Query().Get("q"), pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) schemes(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Properties.Schemes(r.Context(), pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) sourceSystems(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Documents.SourceSystems(r.Context(), pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) listProperties(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Properties.List(r.Context(), principal(r), r.URL.Query().Get("q"), pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) createProperty(w http.ResponseWriter, r *http.Request) error {
	var in property.CreateInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	res, err := h.a.Properties.Create(r.Context(), principal(r), in)
	if err != nil {
		return err
	}
	return created(w, "/properties/"+res.ID.String(), res.Existed, res)
}

func (h *API) getProperty(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	p, err := h.a.Properties.Get(r.Context(), principal(r), id)
	if err != nil {
		return err
	}
	return ok(w, p)
}

func (h *API) propertyDocuments(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Documents.ForProperty(r.Context(), principal(r), id, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) ingestSourced(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		UploadID        uuid.UUID  `json:"uploadId"`
		SourceSystem    string     `json:"sourceSystem"`
		Title           string     `json:"title"`
		RetrievalMethod string     `json:"retrievalMethod"`
		SourceRecordRef string     `json:"sourceRecordRef"`
		RecordAsOf      dates.Date `json:"recordAsOf"`
		SearchRequestID *uuid.UUID `json:"searchRequestId"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	snap, isNew, err := h.a.Documents.IngestSourced(r.Context(), principal(r), documents.SourcedInput{
		PropertyUnitID: id, UploadID: in.UploadID, SourceSystem: in.SourceSystem, Title: in.Title,
		RetrievalMethod: in.RetrievalMethod, SourceRecordRef: in.SourceRecordRef, RecordAsOf: in.RecordAsOf,
		SearchRequestID: in.SearchRequestID,
	})
	if err != nil {
		return err
	}
	return created(w, "/documents/"+snap.String(), !isNew, map[string]uuid.UUID{"id": snap})
}

// ---------------------------------------------------------------- documents

func (h *API) library(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	var waiting bool
	switch r.URL.Query().Get("updatesWaiting") {
	case "", "false":
	case "true":
		waiting = true
	default:
		return apperr.BadRequest("updatesWaiting must be true or false")
	}
	l, err := h.a.Documents.Library(r.Context(), principal(r), pp, waiting)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) getDocument(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	d, err := h.a.Documents.Get(r.Context(), principal(r), id)
	if err != nil {
		return err
	}
	integ, err := proof.ForSnapshot(r.Context(), h.a.Pool, d.ID, d.ContentSHA256)
	if err != nil {
		return err
	}
	return ok(w, map[string]any{"document": d, "canOpen": d.CanOpen(), "integrity": integ})
}

func (h *API) quote(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	q, err := h.a.Documents.Quote(r.Context(), principal(r), id)
	if err != nil {
		return err
	}
	return ok(w, q)
}

func (h *API) unlock(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" || len(key) > 200 {
		return apperr.Invalid("send an Idempotency-Key header (1 to 200 characters) so a retry cannot charge twice").
			WithCode("idempotency_key_required")
	}
	e, err := h.a.Documents.Unlock(r.Context(), principal(r), id, key)
	if err != nil {
		return err
	}
	return created(w, "", e.AlreadyHeld || e.Owned, e)
}

func (h *API) download(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	purpose := strings.TrimSpace(r.URL.Query().Get("purpose"))
	if utf8.RuneCountInString(purpose) > 200 {
		return apperr.BadRequest("purpose is too long (max 200 characters)")
	}
	c, err := h.a.Documents.Open(r.Context(), principal(r), id, "download", purpose)
	if err != nil {
		return err
	}
	ext := map[string]string{"application/pdf": ".pdf", "image/jpeg": ".jpg", "image/png": ".png", "image/tiff": ".tif"}[c.Document.MediaType]
	serveFile(w, c.Document.MediaType, c.Document.ID.String()+ext, c.Document.ContentSHA256, c.Bytes)
	return nil
}

func (h *API) accessLog(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Documents.AccessLog(r.Context(), principal(r), id, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}
