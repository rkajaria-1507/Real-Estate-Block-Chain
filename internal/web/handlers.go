package web

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpapi"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/review"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/searchreq"
)

func principal(r *http.Request) *auth.Principal { return auth.FromContext(r.Context()) }

// ---------------------------------------------------------------- public

func (w *Web) home(rw http.ResponseWriter, r *http.Request) {
	w.render(rw, r, http.StatusOK, "home", "Property records, compared and kept tamper-evident", nil)
}

func (w *Web) help(rw http.ResponseWriter, r *http.Request) {
	w.render(rw, r, http.StatusOK, "help", "Help", nil)
}

type loginData struct {
	withError
	Email string
	Next  string
}

func safeNext(n string) string {
	// only local absolute paths: "//evil.com" and "https://..." are open redirects
	if strings.HasPrefix(n, "/") && !strings.HasPrefix(n, "//") && !strings.HasPrefix(n, "/\\") {
		return n
	}
	return "/app"
}

func (w *Web) loginPage(rw http.ResponseWriter, r *http.Request) {
	if principal(r) != nil {
		http.Redirect(rw, r, "/app", http.StatusSeeOther)
		return
	}
	w.render(rw, r, http.StatusOK, "login", "Log in", loginData{Next: safeNext(r.URL.Query().Get("next"))})
}

func (w *Web) login(rw http.ResponseWriter, r *http.Request) {
	email := r.PostFormValue("email")
	next := safeNext(r.PostFormValue("next"))
	s, err := w.a.Auth.Login(r.Context(), email, r.PostFormValue("password"), httpx.ClientIP(r, w.a.Cfg.TrustedProxyHops))
	if err != nil {
		if httpx.Status(err) >= 500 {
			w.fail(rw, r, err)
			return
		}
		w.render(rw, r, http.StatusUnauthorized, "login", "Log in",
			loginData{withError: withError{Err: apperr.PublicMessage(err)}, Email: email, Next: next})
		return
	}
	w.setCookie(rw, sessionCookie, s.Token, s.ExpiresAt)
	http.Redirect(rw, r, next, http.StatusSeeOther)
}

type signupData struct {
	withError
	Kind, OrgName, Name, Email string
}

func (w *Web) signupPage(rw http.ResponseWriter, r *http.Request) {
	w.render(rw, r, http.StatusOK, "signup", "Create an account", signupData{Kind: "law_firm"})
}

func (w *Web) signup(rw http.ResponseWriter, r *http.Request) {
	in := auth.SignupInput{
		OrgKind: r.PostFormValue("kind"), OrgName: r.PostFormValue("orgName"),
		Name: r.PostFormValue("name"), Email: r.PostFormValue("email"), Password: r.PostFormValue("password"),
	}
	s, err := w.a.Auth.Signup(r.Context(), in)
	if err != nil {
		if httpx.Status(err) >= 500 {
			w.fail(rw, r, err)
			return
		}
		w.render(rw, r, httpx.Status(err), "signup", "Create an account", signupData{
			withError: withError{Err: apperr.PublicMessage(err)}, Kind: in.OrgKind, OrgName: in.OrgName, Name: in.Name, Email: in.Email})
		return
	}
	w.setCookie(rw, sessionCookie, s.Token, s.ExpiresAt)
	w.redirect(rw, r, "/app", "Welcome. Add your first property to get started.")
}

func (w *Web) logout(rw http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := w.a.Auth.Logout(r.Context(), c.Value); err != nil {
			w.fail(rw, r, err)
			return
		}
	}
	w.clearCookie(rw, sessionCookie)
	http.Redirect(rw, r, "/", http.StatusSeeOther)
}

// ---------------------------------------------------------------- customer

type dashboardData struct {
	Properties  []property.Property
	Submissions []review.Submission
	Searches    []searchreq.Request
	Unlocked    int
	Visible     int
	Queue       int
	Sourcing    int
}

func (w *Web) dashboard(rw http.ResponseWriter, r *http.Request) {
	p := principal(r)
	ctx := r.Context()
	var d dashboardData
	var err error
	if d.Properties, err = w.a.Properties.List(ctx, p); err != nil {
		w.fail(rw, r, err)
		return
	}
	if p.IsPlatform() {
		if p.Can(auth.PermReviewWork) {
			q, err := w.a.Review.Queue(ctx, p)
			if err != nil {
				w.fail(rw, r, err)
				return
			}
			d.Queue = len(q)
		}
		if p.Can(auth.PermSearchWork) {
			q, err := w.a.Search.Queue(ctx, p)
			if err != nil {
				w.fail(rw, r, err)
				return
			}
			d.Sourcing = len(q)
		}
	} else {
		if d.Submissions, err = w.a.Review.ListMine(ctx, p); err != nil {
			w.fail(rw, r, err)
			return
		}
		if d.Searches, err = w.a.Search.ListMine(ctx, p); err != nil {
			w.fail(rw, r, err)
			return
		}
		docs, err := w.a.Documents.Library(ctx, p)
		if err != nil {
			w.fail(rw, r, err)
			return
		}
		d.Visible = len(docs)
		for _, x := range docs {
			if x.CanOpen() {
				d.Unlocked++
			}
		}
	}
	w.render(rw, r, http.StatusOK, "dashboard", "Your properties", d)
}

type newPropertyData struct {
	withError
	Localities []property.Locality
	Schemes    []property.Scheme
	In         property.CreateInput
}

func (w *Web) newPropertyForm(rw http.ResponseWriter, r *http.Request, status int, in property.CreateInput, errMsg string) {
	locs, err := w.a.Properties.Localities(r.Context())
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	schemes, err := w.a.Properties.Schemes(r.Context())
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	if in.Kind == "" {
		in.Kind = "flat"
	}
	w.render(rw, r, status, "property_new", "Add a property", newPropertyData{withError: withError{Err: errMsg}, Localities: locs, Schemes: schemes, In: in})
}

func (w *Web) newProperty(rw http.ResponseWriter, r *http.Request) {
	w.newPropertyForm(rw, r, http.StatusOK, property.CreateInput{}, "")
}

func (w *Web) createProperty(rw http.ResponseWriter, r *http.Request) {
	in := property.CreateInput{
		Kind: r.PostFormValue("kind"), Label: r.PostFormValue("label"), Address: r.PostFormValue("address"),
		IdentifierCode: r.PostFormValue("identifierScheme"), IdentifierValue: r.PostFormValue("identifierValue"),
	}
	in.LocalityID, _ = uuid.Parse(r.PostFormValue("localityId"))
	res, err := w.a.Properties.Create(r.Context(), principal(r), in)
	if err != nil {
		if httpx.Status(err) >= 500 {
			w.fail(rw, r, err)
			return
		}
		w.newPropertyForm(rw, r, httpx.Status(err), in, apperr.PublicMessage(err))
		return
	}
	msg := "Property added to your list."
	if res.Existed {
		msg = "This property was already on the platform (same identifier), so we added the existing record to your list instead of creating a duplicate."
	}
	w.redirect(rw, r, "/app/properties/"+res.ID.String(), msg)
}

type docGroup struct {
	Source string
	Docs   []documents.Document
}

type propertyData struct {
	Property    *property.Property
	Groups      []docGroup
	Count       int
	Sources     []documents.SourceSystem
	OpenSearch  []searchreq.Request
	Submissions []review.Submission
}

func groupBySource(docs []documents.Document) []docGroup {
	var out []docGroup
	idx := map[string]int{}
	for _, d := range docs {
		i, ok := idx[d.SourceLabel]
		if !ok {
			i = len(out)
			idx[d.SourceLabel] = i
			out = append(out, docGroup{Source: d.SourceLabel})
		}
		out[i].Docs = append(out[i].Docs, d)
	}
	return out
}

func (w *Web) propertyPage(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	p := principal(r)
	prop, err := w.a.Properties.Get(r.Context(), p, id)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	docs, err := w.a.Documents.ForProperty(r.Context(), p, id)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	d := propertyData{Property: prop, Groups: groupBySource(docs), Count: len(docs)}
	if p.Can(auth.PermDocumentIngest) {
		if d.Sources, err = w.a.Documents.SourceSystems(r.Context()); err != nil {
			w.fail(rw, r, err)
			return
		}
	}
	if !p.IsPlatform() {
		subs, err := w.a.Review.ListMine(r.Context(), p)
		if err != nil {
			w.fail(rw, r, err)
			return
		}
		for _, s := range subs {
			if s.PropertyUnitID == id && s.Status != "accepted" && s.Status != "withdrawn" {
				d.Submissions = append(d.Submissions, s)
			}
		}
		reqs, err := w.a.Search.ListMine(r.Context(), p)
		if err != nil {
			w.fail(rw, r, err)
			return
		}
		for _, s := range reqs {
			if s.PropertyUnitID != nil && *s.PropertyUnitID == id && (s.Status == "open" || s.Status == "sourcing") {
				d.OpenSearch = append(d.OpenSearch, s)
			}
		}
	}
	w.render(rw, r, http.StatusOK, "property", prop.Label, d)
}

type libraryGroup struct {
	Property string
	Docs     []documents.Document
}

type libraryData struct {
	Unlocked []documents.Document
	Locked   []libraryGroup
}

func (w *Web) library(rw http.ResponseWriter, r *http.Request) {
	docs, err := w.a.Documents.Library(r.Context(), principal(r))
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	var d libraryData
	idx := map[string]int{}
	for _, x := range docs {
		if x.CanOpen() {
			d.Unlocked = append(d.Unlocked, x)
			continue
		}
		i, ok := idx[x.PropertyLabel]
		if !ok {
			i = len(d.Locked)
			idx[x.PropertyLabel] = i
			d.Locked = append(d.Locked, libraryGroup{Property: x.PropertyLabel})
		}
		d.Locked[i].Docs = append(d.Locked[i].Docs, x)
	}
	w.render(rw, r, http.StatusOK, "library", "All documents", d)
}

type documentData struct {
	Doc       *documents.Document
	Entry     *ledger.Entry
	EntryHash string
	PrevHash  string
	Anchor    *chain.AnchorInfo
	Quote     any
	IdemKey   string
	Access    []documents.AccessEntry
}

func (w *Web) documentPage(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	p := principal(r)
	doc, err := w.a.Documents.Get(r.Context(), p, id)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	d := documentData{Doc: doc, IdemKey: newIdempotencyKey()}
	if d.Entry, err = ledger.LatestFor(r.Context(), w.a.Pool, "source_snapshot", id); err != nil {
		w.fail(rw, r, err)
		return
	}
	if d.Entry != nil {
		d.EntryHash = hexOf(d.Entry.EntryHash)
		d.PrevHash = hexOf(d.Entry.PrevHash)
		if d.Anchor, err = chain.AnchorFor(r.Context(), w.a.Pool, d.Entry.Seq); err != nil {
			w.fail(rw, r, err)
			return
		}
	}
	if !doc.CanOpen() && p.Can(auth.PermDocumentUnlock) {
		q, err := w.a.Documents.Quote(r.Context(), p, id)
		if err != nil {
			w.fail(rw, r, err)
			return
		}
		d.Quote = q
	}
	if d.Access, err = w.a.Documents.AccessLog(r.Context(), p, id); err != nil {
		w.fail(rw, r, err)
		return
	}
	w.render(rw, r, http.StatusOK, "document", doc.Title, d)
}

func (w *Web) unlock(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	e, err := w.a.Documents.Unlock(r.Context(), principal(r), id, r.PostFormValue("idempotencyKey"))
	if err != nil {
		w.back(rw, r, "/app/documents/"+id.String(), err)
		return
	}
	msg := "Unlocked. Your whole organisation can open this document from now on."
	if e.AlreadyHeld {
		msg = "Your organisation had already unlocked this document. Nothing was charged."
	}
	w.redirect(rw, r, "/app/documents/"+id.String(), msg)
}

func (w *Web) documentFile(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	action := "view"
	if r.URL.Query().Get("download") == "1" {
		action = "download"
	}
	c, err := w.a.Documents.Open(r.Context(), principal(r), id, action, "")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	httpapi.ServeContent(rw, c.Document.MediaType, c.Document.ID.String(), c.Document.ContentSHA256, c.Bytes, action == "download")
}

// ---------------------------------------------------------------- submissions

func (w *Web) submissions(rw http.ResponseWriter, r *http.Request) {
	l, err := w.a.Review.ListMine(r.Context(), principal(r))
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	w.render(rw, r, http.StatusOK, "submissions", "Your uploads", l)
}

type newSubmissionData struct {
	withError
	Properties []property.Property
	Selected   string
}

func (w *Web) newSubmission(rw http.ResponseWriter, r *http.Request) {
	props, err := w.a.Properties.List(r.Context(), principal(r))
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	w.render(rw, r, http.StatusOK, "submission_new", "Add your land data", newSubmissionData{Properties: props, Selected: r.URL.Query().Get("property")})
}

func (w *Web) createSubmission(rw http.ResponseWriter, r *http.Request) {
	unit, err := uuid.Parse(r.PostFormValue("propertyId"))
	if err != nil {
		w.back(rw, r, "/app/submissions/new", apperr.Invalid("choose a property"))
		return
	}
	id, err := w.a.Review.Create(r.Context(), principal(r), unit, r.PostFormValue("note"))
	if err != nil {
		w.back(rw, r, "/app/submissions/new", err)
		return
	}
	w.redirect(rw, r, "/app/submissions/"+id.String(), "Draft created. Now attach your files and submit for review.")
}

type submissionData struct {
	Sub     *review.Submission
	IsStaff bool
	CanEdit bool
	Mine    bool
}

func (w *Web) submissionPage(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	p := principal(r)
	s, err := w.a.Review.Get(r.Context(), p, id)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	mine := s.OrganisationID == p.OrgID
	d := submissionData{Sub: s, IsStaff: p.Can(auth.PermReviewWork), Mine: mine,
		CanEdit: mine && (s.Status == "draft" || s.Status == "needs_info")}
	w.render(rw, r, http.StatusOK, "submission", "Upload for "+s.PropertyLabel, d)
}

func (w *Web) uploadFile(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	back := "/app/submissions/" + id.String()
	f, hdr, err := r.FormFile("file")
	if err != nil {
		w.back(rw, r, back, apperr.Invalid("choose a file to upload"))
		return
	}
	defer f.Close()
	if _, err := w.a.Review.AddFile(r.Context(), principal(r), id, hdr.Filename, f); err != nil {
		w.back(rw, r, back, err)
		return
	}
	w.redirect(rw, r, back, "File attached.")
}

func (w *Web) submitSubmission(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	back := "/app/submissions/" + id.String()
	if err := w.a.Review.Submit(r.Context(), principal(r), id, r.PostFormValue("note")); err != nil {
		w.back(rw, r, back, err)
		return
	}
	w.redirect(rw, r, back, "Sent for review. Our team reviews uploads before they appear on your property.")
}

func (w *Web) withdrawSubmission(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	back := "/app/submissions/" + id.String()
	if err := w.a.Review.Withdraw(r.Context(), principal(r), id); err != nil {
		w.back(rw, r, back, err)
		return
	}
	w.redirect(rw, r, back, "Withdrawn.")
}

func (w *Web) submissionFile(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	fid, err := pathID(r, "fid")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	b, media, err := w.a.Review.FileContent(r.Context(), principal(r), id, fid)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	httpapi.ServeContent(rw, media, fid.String(), "", b, false)
}

// ---------------------------------------------------------------- searches

func (w *Web) searches(rw http.ResponseWriter, r *http.Request) {
	l, err := w.a.Search.ListMine(r.Context(), principal(r))
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	w.render(rw, r, http.StatusOK, "searches", "Search requests", l)
}

type newSearchData struct {
	withError
	Properties []property.Property
	Selected   string
}

func (w *Web) newSearch(rw http.ResponseWriter, r *http.Request) {
	props, err := w.a.Properties.List(r.Context(), principal(r))
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	w.render(rw, r, http.StatusOK, "search_new", "Ask us to find records", newSearchData{Properties: props, Selected: r.URL.Query().Get("property")})
}

func (w *Web) createSearch(rw http.ResponseWriter, r *http.Request) {
	in := searchreq.CreateInput{AddressText: r.PostFormValue("addressText"), LandDetails: r.PostFormValue("landDetails"),
		Priority: r.PostFormValue("priority")}
	if v := r.PostFormValue("propertyId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			w.back(rw, r, "/app/searches/new", apperr.Invalid("choose a property"))
			return
		}
		in.PropertyUnitID = &id
	}
	if _, err := w.a.Search.Create(r.Context(), principal(r), in); err != nil {
		w.back(rw, r, "/app/searches/new", err)
		return
	}
	w.redirect(rw, r, "/app/searches", "Request received. Records we find will appear in your document bank.")
}

func (w *Web) cancelSearch(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	if err := w.a.Search.Cancel(r.Context(), principal(r), id); err != nil {
		w.back(rw, r, "/app/searches", err)
		return
	}
	w.redirect(rw, r, "/app/searches", "Request cancelled.")
}

// ---------------------------------------------------------------- staff

func (w *Web) reviewQueue(rw http.ResponseWriter, r *http.Request) {
	q, err := w.a.Review.Queue(r.Context(), principal(r))
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	w.render(rw, r, http.StatusOK, "review_queue", "Review queue", q)
}

func (w *Web) claimNext(rw http.ResponseWriter, r *http.Request) {
	id, err := w.a.Review.ClaimNext(r.Context(), principal(r))
	if err != nil {
		w.back(rw, r, "/staff/review", err)
		return
	}
	w.redirect(rw, r, "/app/submissions/"+id.String(), "Claimed. Describe each file, then accept, reject or ask for more information.")
}

func (w *Web) claim(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	if err := w.a.Review.Claim(r.Context(), principal(r), id); err != nil {
		w.back(rw, r, "/staff/review", err)
		return
	}
	w.redirect(rw, r, "/app/submissions/"+id.String(), "Claimed.")
}

func (w *Web) release(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	if err := w.a.Review.Release(r.Context(), principal(r), id); err != nil {
		w.back(rw, r, "/staff/review", err)
		return
	}
	w.redirect(rw, r, "/staff/review", "Released back to the queue.")
}

func (w *Web) decide(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	back := "/app/submissions/" + id.String()
	d := review.Decision{Outcome: r.PostFormValue("outcome"), Reason: r.PostFormValue("reason")}
	if d.Outcome == "accept" {
		for _, fid := range r.PostForm["fileId"] {
			fileID, err := uuid.Parse(fid)
			if err != nil {
				w.back(rw, r, back, apperr.Invalid("bad file id"))
				return
			}
			asOf, err := time.Parse(time.DateOnly, r.PostFormValue("asOf_"+fid))
			if err != nil {
				w.back(rw, r, back, apperr.Invalid("give the record date for every file (YYYY-MM-DD)"))
				return
			}
			d.Files = append(d.Files, review.FileMeta{FileID: fileID, Title: r.PostFormValue("title_" + fid),
				SourceRecordRef: r.PostFormValue("ref_" + fid), RecordAsOf: asOf})
		}
	}
	if err := w.a.Review.Decide(r.Context(), principal(r), id, d); err != nil {
		w.back(rw, r, back, err)
		return
	}
	w.redirect(rw, r, "/staff/review", "Decision recorded.")
}

func (w *Web) sourcingQueue(rw http.ResponseWriter, r *http.Request) {
	q, err := w.a.Search.Queue(r.Context(), principal(r))
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	w.render(rw, r, http.StatusOK, "sourcing_queue", "Search requests to work", q)
}

type sourcingData struct {
	Req        *searchreq.Request
	Properties []property.Property
	Sources    []documents.SourceSystem
	Docs       []documents.Document
}

func (w *Web) sourcingPage(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	p := principal(r)
	if err := p.Require(auth.PermSearchWork); err != nil {
		w.fail(rw, r, err)
		return
	}
	req, err := w.a.Search.Get(r.Context(), p, id)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	d := sourcingData{Req: req}
	if d.Properties, err = w.a.Properties.List(r.Context(), p); err != nil {
		w.fail(rw, r, err)
		return
	}
	sort.Slice(d.Properties, func(i, j int) bool { return d.Properties[i].Label < d.Properties[j].Label })
	if d.Sources, err = w.a.Documents.SourceSystems(r.Context()); err != nil {
		w.fail(rw, r, err)
		return
	}
	if req.PropertyUnitID != nil {
		if d.Docs, err = w.a.Documents.ForProperty(r.Context(), p, *req.PropertyUnitID); err != nil {
			w.fail(rw, r, err)
			return
		}
	}
	w.render(rw, r, http.StatusOK, "sourcing", "Search request", d)
}

func (w *Web) startSourcing(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	back := "/staff/sourcing/" + id.String()
	unit, err := uuid.Parse(r.PostFormValue("propertyId"))
	if err != nil {
		w.back(rw, r, back, apperr.Invalid("choose the property this request is about"))
		return
	}
	if err := w.a.Search.StartSourcing(r.Context(), principal(r), id, unit, r.PostFormValue("route")); err != nil {
		w.back(rw, r, back, err)
		return
	}
	w.redirect(rw, r, back, "Sourcing started.")
}

func (w *Web) attachSourced(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	back := "/staff/sourcing/" + id.String()
	req, err := w.a.Search.Get(r.Context(), principal(r), id)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	if req.PropertyUnitID == nil {
		w.back(rw, r, back, apperr.Conflict("start sourcing first"))
		return
	}
	in, err := httpapi.SourcedFromMultipart(r, w.a.Cfg.MaxUploadBytes, *req.PropertyUnitID)
	if err != nil {
		w.back(rw, r, back, err)
		return
	}
	in.SearchRequestID = &id
	if _, err := w.a.Documents.IngestSourced(r.Context(), principal(r), *in); err != nil {
		w.back(rw, r, back, err)
		return
	}
	w.redirect(rw, r, back, "Record stored, fingerprinted on the ledger, and shared with the requesting customer.")
}

func (w *Web) closeSearch(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	back := "/staff/sourcing/" + id.String()
	var cost *int64
	if v := strings.TrimSpace(r.PostFormValue("costRupees")); v != "" {
		rupees, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			w.back(rw, r, back, apperr.Invalid("cost must be whole rupees"))
			return
		}
		paise := rupees * 100
		cost = &paise
	}
	if err := w.a.Search.Close(r.Context(), principal(r), id, r.PostFormValue("outcome"), r.PostFormValue("note"), cost); err != nil {
		w.back(rw, r, back, err)
		return
	}
	w.redirect(rw, r, "/staff/sourcing", "Request closed.")
}

func (w *Web) ingestForProperty(rw http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "id")
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	back := "/app/properties/" + id.String()
	in, err := httpapi.SourcedFromMultipart(r, w.a.Cfg.MaxUploadBytes, id)
	if err != nil {
		w.back(rw, r, back, err)
		return
	}
	in.SearchRequestID = nil // only the request flow grants customers sight
	if _, err := w.a.Documents.IngestSourced(r.Context(), principal(r), *in); err != nil {
		w.back(rw, r, back, err)
		return
	}
	w.redirect(rw, r, back, "Record stored and fingerprinted on the ledger.")
}

type ledgerData struct {
	Head      ledger.Head
	HeadHash  string
	GoResult  ledger.VerifyResult
	SQLResult ledger.VerifyResult
	Anchors   []chain.AnchorInfo
	Recent    []ledgerRow
}

type ledgerRow struct {
	ledger.Entry
	Hash string
}

func (w *Web) ledgerPage(rw http.ResponseWriter, r *http.Request) {
	p := principal(r)
	if err := p.Require(auth.PermLedgerView); err != nil {
		w.fail(rw, r, err)
		return
	}
	ctx := r.Context()
	var d ledgerData
	var err error
	if d.Head, err = ledger.GetHead(ctx, w.a.Pool); err != nil {
		w.fail(rw, r, err)
		return
	}
	d.HeadHash = hexOf(d.Head.LastHash)
	if d.GoResult, err = ledger.VerifyGo(ctx, w.a.Pool); err != nil {
		w.fail(rw, r, err)
		return
	}
	if d.SQLResult, err = ledger.VerifySQL(ctx, w.a.Pool); err != nil {
		w.fail(rw, r, err)
		return
	}
	if d.Anchors, err = chain.Recent(ctx, w.a.Pool, 20); err != nil {
		w.fail(rw, r, err)
		return
	}
	from := d.Head.LastSeq - 19
	if from < 1 {
		from = 1
	}
	entries, err := ledger.Range(ctx, w.a.Pool, from, d.Head.LastSeq)
	if err != nil {
		w.fail(rw, r, err)
		return
	}
	for i := len(entries) - 1; i >= 0; i-- {
		d.Recent = append(d.Recent, ledgerRow{Entry: entries[i], Hash: hexOf(entries[i].EntryHash)})
	}
	w.render(rw, r, http.StatusOK, "ledger", "Ledger", d)
}

func hexOf(b [32]byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 64)
	for i, x := range b {
		out[i*2], out[i*2+1] = digits[x>>4], digits[x&0xf]
	}
	return string(out)
}
