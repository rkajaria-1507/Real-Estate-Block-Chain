// Package httpapi is the JSON API at /api/v1, described by api/openapi.yaml.
//
// Authentication is the identity provider's access token (Supabase Auth) as
// "Authorization: Bearer <jwt>". There are no cookies, so there is no CSRF
// surface, and no CORS: the web app calls the API from its own server or
// through a same-origin rewrite. Every error is an RFC 9457 problem document
// with a stable "code".
package httpapi

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ratelimit"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/upload"
)

// API serves /api/v1.
type API struct{ a *app.App }

// New builds the API.
func New(a *app.App) *API { return &API{a: a} }

// handlerFunc is a handler that returns its error instead of writing it.
type handlerFunc func(w http.ResponseWriter, r *http.Request) error

func (h *API) h(fn handlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(w, r); err != nil {
			httpx.WriteProblem(w, r, err)
		}
	}
}

// Routes returns the router to mount at /api/v1.
func (h *API) Routes() http.Handler {
	r := chi.NewRouter()
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteProblem(w, r, apperr.NotFound("no such endpoint"))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteProblem(w, r, apperr.New(apperr.KindMethodNotAllowed, "method not allowed"))
	})

	// Public: no token, rate limited per client address.
	r.Route("/public", func(r chi.Router) {
		r.Post("/check", h.h(h.publicCheck))
		r.Get("/ledger/head", h.h(h.publicLedgerHead))
		r.Get("/invitations/lookup", h.h(h.lookupInvitation))
		r.Post("/access-requests", h.h(h.createAccessRequest))
	})

	// Payment provider callbacks: signature-authenticated, not token-authenticated.
	r.Post("/webhooks/payments/{provider}", h.h(h.paymentWebhook))

	r.Group(func(r chi.Router) {
		r.Use(h.identify)
		// A verified identity without a membership may accept an invitation.
		r.Post("/invitations/accept", h.h(h.acceptInvitation))

		r.Group(func(r chi.Router) {
			r.Use(h.resolve)
			h.accountRoutes(r)
			h.catalogRoutes(r)
			h.documentRoutes(r)
			h.uploadRoutes(r)
			h.workRoutes(r)
			h.ledgerRoutes(r)
			h.billingRoutes(r)
		})
	})
	return r
}

// identify verifies the bearer token and stores the identity.
func (h *API) identify(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Get("Authorization")
		if authz == "" {
			httpx.WriteProblem(w, r, apperr.Unauthenticated())
			return
		}
		scheme, tok, ok := strings.Cut(authz, " ")
		if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(tok) == "" {
			httpx.WriteProblem(w, r, apperr.InvalidToken())
			return
		}
		id, err := h.a.Verifier.Verify(r.Context(), strings.TrimSpace(tok))
		if err != nil {
			httpx.Logger(r.Context()).Info("token rejected", "reason", err.Error())
			httpx.WriteProblem(w, r, apperr.InvalidToken())
			return
		}
		next.ServeHTTP(w, r.WithContext(auth.WithIdentity(r.Context(), id)))
	})
}

// resolve maps the identity to an active membership.
func (h *API) resolve(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, err := h.a.Resolver.Resolve(r.Context(), auth.IdentityFrom(r.Context()))
		if err != nil {
			httpx.WriteProblem(w, r, err)
			return
		}
		ctx := auth.WithPrincipal(r.Context(), p)
		// Log the actor id (not PII) so a request can be traced to a member.
		ctx = httpx.WithLogger(ctx, httpx.Logger(ctx).With("actor_id", p.ActorID.String()))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func principal(r *http.Request) *auth.Principal { return auth.FromContext(r.Context()) }

// ---------------------------------------------------------------- helpers

func ok(w http.ResponseWriter, v any) error {
	httpx.WriteJSON(w, http.StatusOK, v)
	return nil
}

// created answers 201 with a Location, or 200 when the resource existed.
func created(w http.ResponseWriter, location string, existed bool, v any) error {
	if location != "" {
		w.Header().Set("Location", "/api/v1"+location)
	}
	status := http.StatusCreated
	if existed {
		status = http.StatusOK
	}
	httpx.WriteJSON(w, status, v)
	return nil
}

func decode(w http.ResponseWriter, r *http.Request, v any) error {
	return httpx.DecodeJSON(w, r, v, httpx.DefaultJSONLimit, false)
}

// decodeOptional accepts an empty body.
func decodeOptional(w http.ResponseWriter, r *http.Request, v any) error {
	return httpx.DecodeJSON(w, r, v, httpx.DefaultJSONLimit, true)
}

// idParam parses a uuid path parameter; a malformed id is simply not found.
func idParam(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.Nil, apperr.NotFound("not found")
	}
	return id, nil
}

func pathID(r *http.Request) (uuid.UUID, error) { return idParam(r, "id") }

func seqParam(r *http.Request) (int64, error) {
	seq, err := strconv.ParseInt(chi.URLParam(r, "seq"), 10, 64)
	if err != nil || seq < 1 {
		return 0, apperr.NotFound("no such ledger entry")
	}
	return seq, nil
}

var statusRe = regexp.MustCompile(`^[a-z_]{1,20}$`)

// statusQuery returns the optional ?status= filter.
func statusQuery(r *http.Request) (string, error) {
	s := r.URL.Query().Get("status")
	if s != "" && !statusRe.MatchString(s) {
		return "", apperr.BadRequest("unknown status")
	}
	return s, nil
}

// limit applies a rate-limit rule to the client address.
func (h *API) limitIP(r *http.Request, rule ratelimit.Rule) error {
	return h.a.Limiter.Allow(r.Context(), rule, httpx.ClientIP(r, h.a.Cfg.TrustedProxyHops))
}

// contentDisposition builds an attachment header with an RFC 6266 ASCII
// fallback and a UTF-8 filename* for everything else.
func contentDisposition(name string) string {
	name = upload.CleanFilename(name)
	ascii := strings.Map(func(r rune) rune {
		if r < 0x20 || r > 0x7e || r == '"' || r == '\\' || r == ';' {
			return '_'
		}
		return r
	}, name)
	return `attachment; filename="` + ascii + `"; filename*=UTF-8''` + pathEscape(name)
}

// pathEscape percent-encodes everything but RFC 5987 attr-chars.
func pathEscape(s string) string {
	const attr = "!#$&+-.^_`|~"
	var b strings.Builder
	for _, c := range []byte(s) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte(attr, c) >= 0:
			b.WriteByte(c)
		default:
			b.WriteString("%" + strings.ToUpper(strconv.FormatInt(int64(c)>>4, 16)) + strings.ToUpper(strconv.FormatInt(int64(c)&15, 16)))
		}
	}
	return b.String()
}

// serveFile writes stored bytes as a download. nosniff and the API's
// default-src 'none' CSP stop a browser rendering them as anything active.
func serveFile(w http.ResponseWriter, media, filename, sha string, b []byte) {
	hd := w.Header()
	hd.Set("Content-Type", media)
	hd.Set("Content-Disposition", contentDisposition(filename))
	hd.Set("Content-Length", strconv.Itoa(len(b)))
	hd.Set("Cache-Control", "private, no-store")
	hd.Set("X-Content-Type-Options", "nosniff")
	if sha != "" {
		hd.Set("X-Content-SHA256", sha)
	}
	w.WriteHeader(http.StatusOK)
	// G705: stored bytes are served as a download of their sniffed type with
	// nosniff and a deny-all CSP, never rendered as HTML by the API.
	_, _ = w.Write(b) //nolint:gosec // see above

}
