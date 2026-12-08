// Package web serves the portal as server-rendered HTML (Go html/template, no
// JavaScript framework, no second deployable). It calls the same services as
// the JSON API, so a richer front end can replace it later without touching
// business logic.
package web

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"strings"
	"time"
	_ "time/tzdata" // IST display works in minimal containers without zoneinfo

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

const (
	sessionCookie = "reb_session"
	flashCookie   = "reb_flash"
)

var ist = mustIST()

func mustIST() *time.Location {
	l, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		panic(err)
	}
	return l
}

// Web serves the portal pages.
type Web struct {
	a     *app.App
	pages map[string]*template.Template
}

// New parses templates once at start-up; a template error fails start-up
// instead of the first request.
func New(a *app.App) (*Web, error) {
	w := &Web{a: a, pages: map[string]*template.Template{}}
	entries, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name := strings.TrimSuffix(strings.TrimPrefix(e, "templates/"), ".html")
		if name == "base" || name == "partials" {
			continue
		}
		t, err := template.New("base.html").Funcs(funcs).ParseFS(templateFS, "templates/base.html", "templates/partials.html", e)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", e, err)
		}
		w.pages[name] = t
	}
	return w, nil
}

// TemplateSources returns every template's raw text (used by the wording test).
func TemplateSources() (map[string]string, error) {
	out := map[string]string{}
	entries, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		b, err := templateFS.ReadFile(e)
		if err != nil {
			return nil, err
		}
		out[e] = string(b)
	}
	return out, nil
}

// Routes returns the portal router.
func (w *Web) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(w.session)
	r.Use(w.csrf)

	static, _ := fs.Sub(staticFS, "static")
	r.Handle("/static/*", http.StripPrefix("/static/", cacheStatic(http.FileServer(http.FS(static)))))

	r.Get("/", w.home)
	r.Get("/help", w.help)
	r.Get("/login", w.loginPage)
	r.Post("/login", w.login)
	r.Get("/signup", w.signupPage)
	r.Post("/signup", w.signup)
	r.Post("/logout", w.logout)

	r.Group(func(r chi.Router) {
		r.Use(w.requireLogin)
		r.Get("/app", w.dashboard)
		r.Get("/app/properties/new", w.newProperty)
		r.Post("/app/properties", w.createProperty)
		r.Get("/app/properties/{id}", w.propertyPage)
		r.Get("/app/documents", w.library)
		r.Get("/app/documents/{id}", w.documentPage)
		r.Post("/app/documents/{id}/unlock", w.unlock)
		r.Get("/app/documents/{id}/file", w.documentFile)

		r.Get("/app/submissions", w.submissions)
		r.Get("/app/submissions/new", w.newSubmission)
		r.Post("/app/submissions", w.createSubmission)
		r.Get("/app/submissions/{id}", w.submissionPage)
		r.Post("/app/submissions/{id}/files", w.uploadFile)
		r.Post("/app/submissions/{id}/submit", w.submitSubmission)
		r.Post("/app/submissions/{id}/withdraw", w.withdrawSubmission)
		r.Get("/app/submissions/{id}/files/{fid}", w.submissionFile)

		r.Get("/app/searches", w.searches)
		r.Get("/app/searches/new", w.newSearch)
		r.Post("/app/searches", w.createSearch)
		r.Post("/app/searches/{id}/cancel", w.cancelSearch)

		r.Get("/staff/review", w.reviewQueue)
		r.Post("/staff/review/next", w.claimNext)
		r.Post("/staff/review/{id}/claim", w.claim)
		r.Post("/staff/review/{id}/release", w.release)
		r.Post("/staff/review/{id}/decision", w.decide)

		r.Get("/staff/sourcing", w.sourcingQueue)
		r.Get("/staff/sourcing/{id}", w.sourcingPage)
		r.Post("/staff/sourcing/{id}/start", w.startSourcing)
		r.Post("/staff/sourcing/{id}/documents", w.attachSourced)
		r.Post("/staff/sourcing/{id}/close", w.closeSearch)
		r.Post("/staff/properties/{id}/documents", w.ingestForProperty)

		r.Get("/staff/ledger", w.ledgerPage)
	})
	r.NotFound(func(rw http.ResponseWriter, r *http.Request) { w.fail(rw, r, apperr.NotFound("page not found")) })
	return r
}

func cacheStatic(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		h.ServeHTTP(w, r)
	})
}

// ---------------------------------------------------------------- session

type sessionInfo struct {
	csrf string
}

type sessionKey struct{}

func (w *Web) session(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err == nil && c.Value != "" {
			p, csrf, err := w.a.Auth.Authenticate(r.Context(), c.Value)
			if err != nil {
				w.fail(rw, r, err)
				return
			}
			if p != nil {
				ctx := auth.WithPrincipal(r.Context(), p)
				ctx = contextWith(ctx, sessionKey{}, &sessionInfo{csrf: csrf})
				r = r.WithContext(ctx)
			} else {
				w.clearCookie(rw, sessionCookie) // expired or revoked
			}
		}
		next.ServeHTTP(rw, r)
	})
}

// csrf protects every state-changing request twice: the browser must say the
// request is same-origin (Sec-Fetch-Site / Origin), and a logged-in user's
// form must carry the per-session token.
func (w *Web) csrf(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			next.ServeHTTP(rw, r)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			http.Error(rw, "cross-site request refused", http.StatusForbidden)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "null" {
			u, err := url.Parse(o)
			if err != nil || u.Host != r.Host {
				http.Error(rw, "cross-origin request refused", http.StatusForbidden)
				return
			}
		}
		r.Body = http.MaxBytesReader(rw, r.Body, w.a.Cfg.MaxUploadBytes+(1<<20))
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			if err := r.ParseMultipartForm(8 << 20); err != nil {
				w.fail(rw, r, apperr.TooLarge("the upload is too large (max %d MB)", w.a.Cfg.MaxUploadBytes>>20))
				return
			}
		} else if err := r.ParseForm(); err != nil {
			w.fail(rw, r, apperr.Invalid("could not read the form"))
			return
		}
		if s := sessionFrom(r); s != nil {
			got := r.PostFormValue("csrf")
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.csrf)) != 1 {
				http.Error(rw, "form expired, go back and reload the page", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(rw, r)
	})
}

func sessionFrom(r *http.Request) *sessionInfo {
	s, _ := r.Context().Value(sessionKey{}).(*sessionInfo)
	return s
}

func (w *Web) requireLogin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if auth.FromContext(r.Context()) == nil {
			http.Redirect(rw, r, "/login?next="+url.QueryEscape(r.URL.Path), http.StatusSeeOther)
			return
		}
		next.ServeHTTP(rw, r)
	})
}

func (w *Web) setCookie(rw http.ResponseWriter, name, value string, expires time.Time) {
	http.SetCookie(rw, &http.Cookie{
		Name: name, Value: value, Path: "/", Expires: expires,
		HttpOnly: true, Secure: w.a.Cfg.SecureCookies, SameSite: http.SameSiteLaxMode,
	})
}

func (w *Web) clearCookie(rw http.ResponseWriter, name string) {
	http.SetCookie(rw, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: w.a.Cfg.SecureCookies, SameSite: http.SameSiteLaxMode})
}

// ---------------------------------------------------------------- rendering

type page struct {
	Title     string
	P         *auth.Principal
	CSRF      string
	Flash     string
	Error     string
	Data      any
	Now       time.Time
	Policy    string
	Anchoring string
	Sharing   string
	Path      string
}

func (w *Web) render(rw http.ResponseWriter, r *http.Request, status int, name, title string, data any) {
	t, ok := w.pages[name]
	if !ok {
		w.a.Log.Error("missing template", "name", name)
		http.Error(rw, "internal error", http.StatusInternalServerError)
		return
	}
	pg := page{Title: title, P: auth.FromContext(r.Context()), Data: data, Now: time.Now(),
		Policy: w.a.Documents.Policy(), Anchoring: w.a.Cfg.AnchorBackend, Sharing: string(w.a.Cfg.DocumentSharing),
		Path: r.URL.Path}
	if s := sessionFrom(r); s != nil {
		pg.CSRF = s.csrf
	}
	if c, err := r.Cookie(flashCookie); err == nil {
		if b, err := base64.RawURLEncoding.DecodeString(c.Value); err == nil {
			pg.Flash = string(b)
		}
		w.clearCookie(rw, flashCookie)
	}
	if e, ok := data.(errorCarrier); ok {
		pg.Error = e.errorMessage()
	}
	var buf bytes.Buffer // render fully first so a template error never sends half a page
	if err := t.ExecuteTemplate(&buf, "base.html", pg); err != nil {
		w.a.Log.Error("render", "template", name, "err", err)
		http.Error(rw, "internal error", http.StatusInternalServerError)
		return
	}
	rw.Header().Set("Content-Type", "text/html; charset=utf-8")
	rw.Header().Set("Cache-Control", "no-store")
	rw.WriteHeader(status)
	_, _ = buf.WriteTo(rw)
}

type errorCarrier interface{ errorMessage() string }

type withError struct{ Err string }

func (e withError) errorMessage() string { return e.Err }

// redirect sends the user on with a one-time message. The message travels in
// a cookie, never in the URL, so nobody can craft a link that shows our page
// with their text in it.
func (w *Web) redirect(rw http.ResponseWriter, r *http.Request, to, flash string) {
	if flash != "" {
		w.setCookie(rw, flashCookie, base64.RawURLEncoding.EncodeToString([]byte(flash)), time.Now().Add(time.Minute))
	}
	http.Redirect(rw, r, to, http.StatusSeeOther)
}

// fail renders an error page. Domain errors show their message; anything
// else is logged and shown as a generic error with the request id.
func (w *Web) fail(rw http.ResponseWriter, r *http.Request, err error) {
	status := httpx.Status(err)
	msg := apperr.PublicMessage(err)
	if status >= 500 {
		w.a.Log.Error("web error", "request_id", httpx.RequestID(r.Context()), "path", r.URL.Path, "err", err)
		msg = "Something went wrong on our side. Reference: " + httpx.RequestID(r.Context())
	}
	if status == http.StatusUnauthorized {
		http.Redirect(rw, r, "/login", http.StatusSeeOther)
		return
	}
	w.render(rw, r, status, "error", http.StatusText(status), withError{Err: msg})
}

// back redirects to the referring page of this site with an error message,
// used after a failed POST so the user stays where they were.
func (w *Web) back(rw http.ResponseWriter, r *http.Request, fallback string, err error) {
	if httpx.Status(err) >= 500 {
		w.fail(rw, r, err)
		return
	}
	to := fallback
	if ref, perr := url.Parse(r.Referer()); perr == nil && ref.Host == r.Host && strings.HasPrefix(ref.Path, "/") {
		to = ref.Path
	}
	w.redirect(rw, r, to, "⚠ "+apperr.PublicMessage(err))
}

func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.Nil, apperr.NotFound("not found")
	}
	return id, nil
}

func newIdempotencyKey() string {
	b := make([]byte, 18)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
