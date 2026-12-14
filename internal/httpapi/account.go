package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/iam"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ratelimit"
)

func (h *API) accountRoutes(r chi.Router) {
	r.Get("/me", h.h(h.me))
	r.Get("/dashboard/summary", h.h(h.dashboard))

	r.Get("/organisations", h.h(h.listOrganisations))
	r.Post("/organisations", h.h(h.createOrganisation))
	r.Route("/organisations/{orgId}", func(r chi.Router) {
		r.Get("/", h.h(h.getOrganisation))
		r.Post("/deactivate", h.h(h.setOrganisationActive(false)))
		r.Post("/reactivate", h.h(h.setOrganisationActive(true)))
		r.Get("/members", h.h(h.listMembers))
		r.Patch("/members/{actorId}", h.h(h.updateMember))
		r.Post("/members/{actorId}/deactivate", h.h(h.deactivateMember))
		r.Get("/invitations", h.h(h.listInvitations))
		r.Post("/invitations", h.h(h.createInvitation))
		r.Post("/invitations/{invitationId}/revoke", h.h(h.revokeInvitation))
	})

	r.Get("/access-requests", h.h(h.listAccessRequests))
	r.Get("/access-requests/{id}", h.h(h.getAccessRequest))
	r.Post("/access-requests/{id}/triage", h.h(h.triageAccessRequest))
}

// Me describes the signed-in member.
type Me struct {
	Actor struct {
		ID          uuid.UUID `json:"id"`
		DisplayName string    `json:"displayName"`
		Email       *string   `json:"email"`
	} `json:"actor"`
	Organisation struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"name"`
		Kind string    `json:"kind"`
	} `json:"organisation"`
	Role        auth.Role         `json:"role"`
	Permissions []auth.Permission `json:"permissions"`
	IsStaff     bool              `json:"isStaff"`
	MFARequired bool              `json:"mfaRequired"`
	AAL         string            `json:"aal"`
}

func (h *API) meOf(p *auth.Principal) Me {
	var m Me
	m.Actor.ID, m.Actor.DisplayName = p.ActorID, p.DisplayName
	if p.Email != "" {
		e := p.Email
		m.Actor.Email = &e
	}
	m.Organisation.ID, m.Organisation.Name, m.Organisation.Kind = p.OrgID, p.OrgName, p.OrgKind
	m.Role, m.Permissions, m.IsStaff = p.Role, p.Permissions(), p.IsPlatform()
	m.MFARequired = h.a.Resolver.MFARequired() && p.Role.RequiresMFA()
	m.AAL = p.AAL()
	return m
}

func (h *API) me(w http.ResponseWriter, r *http.Request) error { return ok(w, h.meOf(principal(r))) }

func (h *API) dashboard(w http.ResponseWriter, r *http.Request) error {
	s, err := h.a.Dashboard.For(r.Context(), principal(r))
	if err != nil {
		return err
	}
	return ok(w, s)
}

func (h *API) acceptInvitation(w http.ResponseWriter, r *http.Request) error {
	id := auth.IdentityFrom(r.Context())
	if err := h.a.Limiter.Allow(r.Context(), ratelimit.InvitationAccept, id.Subject); err != nil {
		return err
	}
	var in struct {
		Token       string `json:"token"`
		DisplayName string `json:"displayName"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if _, err := h.a.IAM.AcceptInvitation(r.Context(), id, in.Token, in.DisplayName); err != nil {
		return err
	}
	p, err := h.a.Resolver.Member(r.Context(), id)
	if err != nil {
		return err
	}
	return created(w, "/me", false, h.meOf(p))
}

// ---------------------------------------------------------------- organisations

func (h *API) listOrganisations(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.IAM.ListOrganisations(r.Context(), principal(r), r.URL.Query().Get("q"), pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) createOrganisation(w http.ResponseWriter, r *http.Request) error {
	var in iam.OrganisationInput
	if err := decode(w, r, &in); err != nil {
		return err
	}
	o, err := h.a.IAM.CreateOrganisation(r.Context(), principal(r), in)
	if err != nil {
		return err
	}
	return created(w, "/organisations/"+o.ID.String(), false, o)
}

func (h *API) getOrganisation(w http.ResponseWriter, r *http.Request) error {
	id, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	o, err := h.a.IAM.GetOrganisation(r.Context(), principal(r), id)
	if err != nil {
		return err
	}
	return ok(w, o)
}

func (h *API) setOrganisationActive(active bool) handlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := idParam(r, "orgId")
		if err != nil {
			return err
		}
		o, err := h.a.IAM.SetOrganisationActive(r.Context(), principal(r), id, active)
		if err != nil {
			return err
		}
		return ok(w, o)
	}
}

func (h *API) listMembers(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	l, err := h.a.IAM.ListMembers(r.Context(), principal(r), org, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) updateMember(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	actor, err := idParam(r, "actorId")
	if err != nil {
		return err
	}
	var in struct {
		Role auth.Role `json:"role"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	m, err := h.a.IAM.UpdateMemberRole(r.Context(), principal(r), org, actor, in.Role)
	if err != nil {
		return err
	}
	return ok(w, m)
}

func (h *API) deactivateMember(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	actor, err := idParam(r, "actorId")
	if err != nil {
		return err
	}
	m, err := h.a.IAM.DeactivateMember(r.Context(), principal(r), org, actor)
	if err != nil {
		return err
	}
	return ok(w, m)
}

func (h *API) listInvitations(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	st, err := statusQuery(r)
	if err != nil {
		return err
	}
	l, err := h.a.IAM.ListInvitations(r.Context(), principal(r), org, st, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) createInvitation(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	var in struct {
		Email string    `json:"email"`
		Role  auth.Role `json:"role"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	res, err := h.a.IAM.CreateInvitation(r.Context(), principal(r), org, in.Email, in.Role)
	if err != nil {
		return err
	}
	return created(w, "/organisations/"+org.String()+"/invitations", false, res)
}

func (h *API) revokeInvitation(w http.ResponseWriter, r *http.Request) error {
	org, err := idParam(r, "orgId")
	if err != nil {
		return err
	}
	id, err := idParam(r, "invitationId")
	if err != nil {
		return err
	}
	inv, err := h.a.IAM.RevokeInvitation(r.Context(), principal(r), org, id)
	if err != nil {
		return err
	}
	return ok(w, inv)
}

// ---------------------------------------------------------------- access requests

func (h *API) listAccessRequests(w http.ResponseWriter, r *http.Request) error {
	pp, err := page.FromRequest(r)
	if err != nil {
		return err
	}
	st, err := statusQuery(r)
	if err != nil {
		return err
	}
	l, err := h.a.IAM.ListAccessRequests(r.Context(), principal(r), st, pp)
	if err != nil {
		return err
	}
	return ok(w, l)
}

func (h *API) getAccessRequest(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	x, err := h.a.IAM.GetAccessRequest(r.Context(), principal(r), id)
	if err != nil {
		return err
	}
	return ok(w, x)
}

func (h *API) triageAccessRequest(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Status string  `json:"status"`
		Note   *string `json:"note"`
	}
	if err := decode(w, r, &in); err != nil {
		return err
	}
	x, err := h.a.IAM.TriageAccessRequest(r.Context(), principal(r), id, in.Status, in.Note)
	if err != nil {
		return err
	}
	return ok(w, x)
}
