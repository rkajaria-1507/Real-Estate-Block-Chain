// Package httpapi is the JSON API (/api/v1). It is the contract a richer
// front end or a lender integration would use; the server-rendered pages call
// the same services directly.
//
// Authentication is a Bearer token from POST /api/v1/auth/login. The API does
// not accept the browser session cookie, so it needs no CSRF protection.
package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/review"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/searchreq"
)

// API serves /api/v1.
type API struct{ a *app.App }

// New builds the API.
func New(a *app.App) *API { return &API{a: a} }

// Routes returns the router to mount at /api/v1.
func (h *API) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(h.authenticate)
	r.Post("/auth/login", h.login)

	r.Group(func(r chi.Router) {
		r.Use(requireAuth)
		r.Post("/auth/logout", h.logout)
		r.Get("/me", h.me)

		r.Get("/localities", h.localities)
		r.Get("/identifier-schemes", h.schemes)
		r.Get("/properties", h.listProperties)
		r.Post("/properties", h.createProperty)
		r.Get("/properties/{id}", h.getProperty)
		r.Get("/properties/{id}/documents", h.propertyDocuments)
		r.Post("/properties/{id}/sourced-documents", h.ingestSourced)

		r.Get("/documents", h.library)
		r.Get("/documents/{id}", h.getDocument)
		r.Get("/documents/{id}/quote", h.quote)
		r.Post("/documents/{id}/unlock", h.unlock)
		r.Get("/documents/{id}/download", h.download)

		r.Get("/submissions", h.listSubmissions)
		r.Post("/submissions", h.createSubmission)
		r.Get("/submissions/{id}", h.getSubmission)
		r.Post("/submissions/{id}/files", h.addFile)
		r.Post("/submissions/{id}/submit", h.submit)
		r.Post("/submissions/{id}/withdraw", h.withdraw)

		r.Get("/review/queue", h.reviewQueue)
		r.Post("/review/claim-next", h.claimNext)
		r.Post("/review/{id}/claim", h.claim)
		r.Post("/review/{id}/release", h.release)
		r.Post("/review/{id}/decision", h.decide)

		r.Get("/search-requests", h.listSearches)
		r.Post("/search-requests", h.createSearch)
		r.Get("/search-requests/{id}", h.getSearch)
		r.Post("/search-requests/{id}/cancel", h.cancelSearch)
		r.Get("/sourcing/queue", h.sourcingQueue)
		r.Post("/sourcing/{id}/start", h.startSourcing)
		r.Post("/sourcing/{id}/close", h.closeSearch)

		r.Get("/ledger/head", h.ledgerHead)
		r.Get("/ledger/verify", h.ledgerVerify)
		r.Get("/ledger/anchors", h.anchors)
		r.Get("/ledger/entries/{seq}/proof", h.proof)
	})
	r.NotFound(func(w http.ResponseWriter, r *http.Request) { problem(w, r, apperr.NotFound("no such endpoint")) })
	return r
}

// ---------------------------------------------------------------- plumbing

func (h *API) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if tok, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			p, _, err := h.a.Auth.Authenticate(r.Context(), strings.TrimSpace(tok))
			if err != nil {
				problem(w, r, err)
				return
			}
			if p != nil {
				r = r.WithContext(auth.WithPrincipal(r.Context(), p))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.FromContext(r.Context()) == nil {
			problem(w, r, apperr.Unauthenticated())
			return
		}
		next.ServeHTTP(w, r)
	})
}

func principal(r *http.Request) *auth.Principal { return auth.FromContext(r.Context()) }

// problem writes an RFC 9457 problem document. Internal errors are logged by
// the caller's middleware and never echoed.
func problem(w http.ResponseWriter, r *http.Request, err error) {
	status := httpx.Status(err)
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":      "about:blank",
		"title":     http.StatusText(status),
		"status":    status,
		"detail":    apperr.PublicMessage(err),
		"requestId": httpx.RequestID(r.Context()),
	})
}

func (h *API) fail(w http.ResponseWriter, r *http.Request, err error) {
	if httpx.Status(err) >= 500 {
		h.a.Log.Error("api error", "request_id", httpx.RequestID(r.Context()), "path", r.URL.Path, "err", err)
	}
	problem(w, r, err)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return apperr.Invalid("request body is not valid JSON for this endpoint: %v", err)
	}
	return nil
}

func pathID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return uuid.Nil, apperr.NotFound("not found")
	}
	return id, nil
}

func parseDate(s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, apperr.Invalid("dates use the form YYYY-MM-DD")
	}
	return t, nil
}

// ---------------------------------------------------------------- auth

func (h *API) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if err := decode(r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	s, err := h.a.Auth.Login(r.Context(), in.Email, in.Password, httpx.ClientIP(r, h.a.Cfg.TrustedProxyHops))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"token": s.Token, "expiresAt": s.ExpiresAt, "me": meJSON(s.Principal)})
}

func (h *API) logout(w http.ResponseWriter, r *http.Request) {
	tok, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if err := h.a.Auth.Logout(r.Context(), strings.TrimSpace(tok)); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func meJSON(p *auth.Principal) map[string]any {
	return map[string]any{
		"actorId": p.ActorID, "name": p.DisplayName, "email": p.Email, "role": p.Role,
		"organisation": map[string]any{"id": p.OrgID, "name": p.OrgName, "kind": p.OrgKind},
	}
}

func (h *API) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, meJSON(principal(r)))
}

// ---------------------------------------------------------------- properties

func (h *API) localities(w http.ResponseWriter, r *http.Request) {
	l, err := h.a.Properties.Localities(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (h *API) schemes(w http.ResponseWriter, r *http.Request) {
	l, err := h.a.Properties.Schemes(r.Context())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (h *API) listProperties(w http.ResponseWriter, r *http.Request) {
	l, err := h.a.Properties.List(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (h *API) createProperty(w http.ResponseWriter, r *http.Request) {
	var in property.CreateInput
	if err := decode(r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	res, err := h.a.Properties.Create(r.Context(), principal(r), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if res.Existed {
		status = http.StatusOK
	}
	w.Header().Set("Location", "/api/v1/properties/"+res.ID.String())
	writeJSON(w, status, res)
}

func (h *API) getProperty(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	p, err := h.a.Properties.Get(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *API) propertyDocuments(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	d, err := h.a.Documents.ForProperty(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": d})
}

// ---------------------------------------------------------------- documents

func (h *API) library(w http.ResponseWriter, r *http.Request) {
	d, err := h.a.Documents.Library(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": d})
}

func (h *API) getDocument(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	d, err := h.a.Documents.Get(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	out := map[string]any{"document": d}
	if e, err := ledger.LatestFor(r.Context(), h.a.Pool, "source_snapshot", id); err == nil && e != nil {
		out["ledger"] = entryJSON(*e)
		if anc, err := chain.AnchorFor(r.Context(), h.a.Pool, e.Seq); err == nil && anc != nil {
			out["anchor"] = anc
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *API) quote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	q, err := h.a.Documents.Quote(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, q)
}

func (h *API) unlock(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	key := r.Header.Get("Idempotency-Key")
	if key == "" {
		h.fail(w, r, apperr.Invalid("the Idempotency-Key header is required"))
		return
	}
	e, err := h.a.Documents.Unlock(r.Context(), principal(r), id, key)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	status := http.StatusCreated
	if e.AlreadyHeld || e.Owned {
		status = http.StatusOK
	}
	writeJSON(w, status, e)
}

func (h *API) download(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	c, err := h.a.Documents.Open(r.Context(), principal(r), id, "download", r.URL.Query().Get("purpose"))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	ServeContent(w, c.Document.MediaType, c.Document.ID.String(), c.Document.ContentSHA256, c.Bytes, true)
}

// ServeContent writes document bytes with headers that stop browsers from
// sniffing or rendering them as anything but the stored type.
func ServeContent(w http.ResponseWriter, media, name, sha string, b []byte, attachment bool) {
	ext := map[string]string{"application/pdf": ".pdf", "image/jpeg": ".jpg", "image/png": ".png"}[media]
	disp := "inline"
	if attachment {
		disp = "attachment"
	}
	w.Header().Set("Content-Type", media)
	w.Header().Set("Content-Disposition", disp+`; filename="`+name+ext+`"`)
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Header().Set("Cache-Control", "private, no-store")
	if sha != "" {
		w.Header().Set("X-Content-SHA256", sha)
	}
	_, _ = w.Write(b)
}

func (h *API) ingestSourced(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	in, err := SourcedFromMultipart(r, h.a.Cfg.MaxUploadBytes, id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	snap, err := h.a.Documents.IngestSourced(r.Context(), principal(r), *in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": snap})
}

// ---------------------------------------------------------------- submissions

func (h *API) listSubmissions(w http.ResponseWriter, r *http.Request) {
	l, err := h.a.Review.ListMine(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (h *API) createSubmission(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PropertyID uuid.UUID `json:"propertyId"`
		Note       string    `json:"note"`
	}
	if err := decode(r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	id, err := h.a.Review.Create(r.Context(), principal(r), in.PropertyID, in.Note)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *API) getSubmission(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	s, err := h.a.Review.Get(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *API) addFile(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, h.a.Cfg.MaxUploadBytes+1<<20)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		h.fail(w, r, uploadErr(err))
		return
	}
	defer f.Close()
	fid, err := h.a.Review.AddFile(r.Context(), principal(r), id, hdr.Filename, f)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": fid})
}

func uploadErr(err error) error {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return apperr.TooLarge("upload is too large")
	}
	return apperr.Invalid("send the file as multipart/form-data in a field called \"file\"")
}

func (h *API) submit(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	if r.ContentLength > 0 {
		if err := decode(r, &in); err != nil {
			h.fail(w, r, err)
			return
		}
	}
	if err := h.a.Review.Submit(r.Context(), principal(r), id, in.Note); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *API) withdraw(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.a.Review.Withdraw(r.Context(), principal(r), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- review

func (h *API) reviewQueue(w http.ResponseWriter, r *http.Request) {
	l, err := h.a.Review.Queue(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (h *API) claimNext(w http.ResponseWriter, r *http.Request) {
	id, err := h.a.Review.ClaimNext(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id})
}

func (h *API) claim(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.a.Review.Claim(r.Context(), principal(r), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *API) release(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.a.Review.Release(r.Context(), principal(r), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *API) decide(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in struct {
		Outcome string `json:"outcome"`
		Reason  string `json:"reason"`
		Files   []struct {
			FileID          uuid.UUID `json:"fileId"`
			Title           string    `json:"title"`
			SourceRecordRef string    `json:"sourceRecordRef"`
			RecordAsOf      string    `json:"recordAsOf"`
		} `json:"files"`
	}
	if err := decode(r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	d := review.Decision{Outcome: in.Outcome, Reason: in.Reason}
	for _, f := range in.Files {
		asOf, err := parseDate(f.RecordAsOf)
		if err != nil {
			h.fail(w, r, err)
			return
		}
		d.Files = append(d.Files, review.FileMeta{FileID: f.FileID, Title: f.Title, SourceRecordRef: f.SourceRecordRef, RecordAsOf: asOf})
	}
	if err := h.a.Review.Decide(r.Context(), principal(r), id, d); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- search

func (h *API) listSearches(w http.ResponseWriter, r *http.Request) {
	l, err := h.a.Search.ListMine(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (h *API) createSearch(w http.ResponseWriter, r *http.Request) {
	var in searchreq.CreateInput
	if err := decode(r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	id, err := h.a.Search.Create(r.Context(), principal(r), in)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

func (h *API) getSearch(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	s, err := h.a.Search.Get(r.Context(), principal(r), id)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}

func (h *API) cancelSearch(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.a.Search.Cancel(r.Context(), principal(r), id); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *API) sourcingQueue(w http.ResponseWriter, r *http.Request) {
	l, err := h.a.Search.Queue(r.Context(), principal(r))
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

func (h *API) startSourcing(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in struct {
		PropertyID uuid.UUID `json:"propertyId"`
		Route      string    `json:"route"`
	}
	if err := decode(r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.a.Search.StartSourcing(r.Context(), principal(r), id, in.PropertyID, in.Route); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *API) closeSearch(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	var in struct {
		Outcome   string `json:"outcome"`
		Note      string `json:"note"`
		CostPaise *int64 `json:"sourcingCostPaise"`
	}
	if err := decode(r, &in); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.a.Search.Close(r.Context(), principal(r), id, in.Outcome, in.Note, in.CostPaise); err != nil {
		h.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------------------------------------------------------- ledger

func entryJSON(e ledger.Entry) map[string]any {
	return map[string]any{
		"seq": e.Seq, "recordedAt": e.RecordedAt, "entityType": e.EntityType, "entityId": e.EntityID,
		"event": e.Event, "payloadSha256": hexs(e.PayloadSHA256), "prevHash": hexs(e.PrevHash), "entryHash": hexs(e.EntryHash),
	}
}

func (h *API) requireLedger(w http.ResponseWriter, r *http.Request) bool {
	if err := principal(r).Require(auth.PermLedgerView); err != nil {
		h.fail(w, r, err)
		return false
	}
	return true
}

func (h *API) ledgerHead(w http.ResponseWriter, r *http.Request) {
	if !h.requireLedger(w, r) {
		return
	}
	hd, err := ledger.GetHead(r.Context(), h.a.Pool)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lastSeq": hd.LastSeq, "lastHash": hexs(hd.LastHash)})
}

func (h *API) ledgerVerify(w http.ResponseWriter, r *http.Request) {
	if !h.requireLedger(w, r) {
		return
	}
	goRes, err := ledger.VerifyGo(r.Context(), h.a.Pool)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	sqlRes, err := ledger.VerifySQL(r.Context(), h.a.Pool)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"go": goRes, "sql": sqlRes,
		"intact": goRes.FirstBadSeq == nil && sqlRes.FirstBadSeq == nil})
}

func (h *API) anchors(w http.ResponseWriter, r *http.Request) {
	if !h.requireLedger(w, r) {
		return
	}
	l, err := chain.Recent(r.Context(), h.a.Pool, 50)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": l})
}

// proof returns the Merkle audit path tying one ledger entry to its anchored
// batch root, so an outsider can check it against the chain (doc 03 s2.6).
func (h *API) proof(w http.ResponseWriter, r *http.Request) {
	if !h.requireLedger(w, r) {
		return
	}
	seq, err := strconv.ParseInt(chi.URLParam(r, "seq"), 10, 64)
	if err != nil || seq < 1 {
		h.fail(w, r, apperr.NotFound("no such entry"))
		return
	}
	anc, err := chain.AnchorFor(r.Context(), h.a.Pool, seq)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if anc == nil {
		h.fail(w, r, apperr.NotFound("entry %d is not anchored yet", seq))
		return
	}
	entries, err := ledger.Range(r.Context(), h.a.Pool, anc.FromSeq, anc.ToSeq)
	if err != nil {
		h.fail(w, r, err)
		return
	}
	leaves := make([][32]byte, len(entries))
	for i, e := range entries {
		leaves[i] = e.EntryHash
	}
	idx := int(seq - anc.FromSeq)
	path := ledger.MerkleProof(leaves, idx)
	hexPath := make([]string, len(path))
	for i, p := range path {
		hexPath[i] = hexs(p)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"entry": entryJSON(entries[idx]), "anchor": anc, "leafIndex": idx, "treeSize": len(leaves),
		"auditPath": hexPath, "algorithm": "RFC 6962 Merkle tree hash over entry_hash values",
	})
}
