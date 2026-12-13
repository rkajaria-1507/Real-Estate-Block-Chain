package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/dates"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/review"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/searchreq"
)

func (h *API) workRoutes(r chi.Router) {
	r.Get("/submissions", h.h(h.listSubmissions))
	r.Post("/submissions", h.h(h.createSubmission))
	r.Get("/submissions/{id}", h.h(h.getSubmission))
	r.Post("/submissions/{id}/files", h.h(h.attachFile))
	r.Get("/submissions/{id}/files/{fileId}/content", h.h(h.fileContent))
	r.Post("/submissions/{id}/submit", h.h(h.submit))
	r.Post("/submissions/{id}/withdraw", h.h(h.withdraw))

	r.Get("/review/queue", h.h(h.reviewQueue))
	r.Post("/review/claim-next", h.h(h.claimNext))
	r.Post("/review/{id}/claim", h.h(h.claim))
	r.Post("/review/{id}/release", h.h(h.release))
	r.Post("/review/{id}/decision", h.h(h.decide))

	r.Get("/search-requests", h.h(h.listSearches))
	r.Post("/search-requests", h.h(h.createSearch))
	r.Get("/search-requests/{id}", h.h(h.getSearch))
	r.Post("/search-requests/{id}/cancel", h.h(h.cancelSearch))
	r.Get("/sourcing/queue", h.h(h.sourcingQueue))
	r.Post("/sourcing/{id}/start", h.h(h.startSourcing))
	r.Post("/sourcing/{id}/close", h.h(h.closeSearch))
}

// submissionDetail always carries the files array (empty, not absent).
type submissionDetail struct {
	*review.Submission
	Files []review.File `json:"files"`
}

// writeSubmission answers with the submission as the caller now sees it.
func (h *API) writeSubmission(w http.ResponseWriter, r *http.Request, id uuid.UUID, status int) error {
	s, err := h.a.Review.Get(r.Context(), principal(r), id)
	if err != nil {
		return err
	}
	files := s.Files
	if files == nil {
		files = []review.File{}
	}
	if status == http.StatusCreated {
		return created(w, "/submissions/"+id.String(), false, submissionDetail{s, files})
	}
	return ok(w, submissionDetail{s, files})
}

func (h *API) listSubmissions(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	st, err := statusQuery(r)
	if err != nil {
		return err
	}
	l, err := h.a.Review.ListMine(r.Context(), principal(r), st, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) createSubmission(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		PropertyID uuid.UUID `json:"propertyId"`
		Note       string    `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	id, err := h.a.Review.Create(r.Context(), principal(r), in.PropertyID, in.Note)
	if err != nil {
		return err
	}
	return h.writeSubmission(w, r, id, http.StatusCreated)
}

func (h *API) getSubmission(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return h.writeSubmission(w, r, id, http.StatusOK)
}

func (h *API) attachFile(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		UploadID uuid.UUID `json:"uploadId"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	f, isNew, err := h.a.Review.AttachUpload(r.Context(), principal(r), id, in.UploadID)
	if err != nil {
		return err
	}
	return created(w, "/submissions/"+id.String()+"/files/"+f.ID.String()+"/content", !isNew, f)
}

func (h *API) fileContent(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	fileID, err := idParam(r, "fileId")
	if err != nil {
		return err
	}
	f, err := h.a.Review.FileContent(r.Context(), principal(r), id, fileID)
	if err != nil {
		return err
	}
	serveFile(w, f.MediaType, f.Filename, f.SHA256, f.Bytes)
	return nil
}

func (h *API) submit(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Note string `json:"note"`
	}
	if err := decodeOptional(w, r, &in); err != nil {
		return err
	}
	if err := h.a.Review.Submit(r.Context(), principal(r), id, in.Note); err != nil {
		return err
	}
	return h.writeSubmission(w, r, id, http.StatusOK)
}

func (h *API) withdraw(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := h.a.Review.Withdraw(r.Context(), principal(r), id); err != nil {
		return err
	}
	return h.writeSubmission(w, r, id, http.StatusOK)
}

// ---------------------------------------------------------------- review

func (h *API) reviewQueue(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Review.Queue(r.Context(), principal(r), pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) claimNext(w http.ResponseWriter, r *http.Request) error {
	id, err := h.a.Review.ClaimNext(r.Context(), principal(r))
	if err != nil {
		return err
	}
	return h.writeSubmission(w, r, id, http.StatusOK)
}

func (h *API) claim(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := h.a.Review.Claim(r.Context(), principal(r), id); err != nil {
		return err
	}
	return h.writeSubmission(w, r, id, http.StatusOK)
}

func (h *API) release(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := h.a.Review.Release(r.Context(), principal(r), id); err != nil {
		return err
	}
	return h.writeSubmission(w, r, id, http.StatusOK)
}

func (h *API) decide(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Outcome string `json:"outcome"`
		Reason  string `json:"reason"`
		Files   []struct {
			FileID          uuid.UUID  `json:"fileId"`
			Title           string     `json:"title"`
			SourceRecordRef string     `json:"sourceRecordRef"`
			RecordAsOf      dates.Date `json:"recordAsOf"`
		} `json:"files"`
	}
	if err := httpx.DecodeJSON(w, r, &in, 256<<10, false); err != nil {
		return err
	}
	d := review.Decision{Outcome: in.Outcome, Reason: in.Reason}
	for _, f := range in.Files {
		d.Files = append(d.Files, review.FileMeta{FileID: f.FileID, Title: f.Title, SourceRecordRef: f.SourceRecordRef, RecordAsOf: f.RecordAsOf.Time})
	}
	if err := h.a.Review.Decide(r.Context(), principal(r), id, d); err != nil {
		return err
	}
	return h.writeSubmission(w, r, id, http.StatusOK)
}

// ---------------------------------------------------------------- search

func (h *API) writeSearch(w http.ResponseWriter, r *http.Request, id uuid.UUID, isNew bool) error {
	s, err := h.a.Search.Get(r.Context(), principal(r), id)
	if err != nil {
		return err
	}
	if isNew {
		return created(w, "/search-requests/"+id.String(), false, s)
	}
	return ok(w, s)
}

func (h *API) listSearches(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	st, err := statusQuery(r)
	if err != nil {
		return err
	}
	l, err := h.a.Search.ListMine(r.Context(), principal(r), st, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) createSearch(w http.ResponseWriter, r *http.Request) error {
	var in searchreq.CreateInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	id, err := h.a.Search.Create(r.Context(), principal(r), in)
	if err != nil {
		return err
	}
	return h.writeSearch(w, r, id, true)
}

func (h *API) getSearch(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	return h.writeSearch(w, r, id, false)
}

func (h *API) cancelSearch(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	if err := h.a.Search.Cancel(r.Context(), principal(r), id); err != nil {
		return err
	}
	return h.writeSearch(w, r, id, false)
}

func (h *API) sourcingQueue(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.Search.Queue(r.Context(), principal(r), pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) startSourcing(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		PropertyID uuid.UUID `json:"propertyId"`
		Route      string    `json:"route"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if err := h.a.Search.StartSourcing(r.Context(), principal(r), id, in.PropertyID, in.Route); err != nil {
		return err
	}
	return h.writeSearch(w, r, id, false)
}

func (h *API) closeSearch(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Outcome   string `json:"outcome"`
		Note      string `json:"note"`
		CostPaise *int64 `json:"sourcingCostPaise"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if err := h.a.Search.Close(r.Context(), principal(r), id, in.Outcome, in.Note, in.CostPaise); err != nil {
		return err
	}
	return h.writeSearch(w, r, id, false)
}
