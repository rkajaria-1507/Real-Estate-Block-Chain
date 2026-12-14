package auth

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// Problem codes for authorisation failures after a valid token.
const (
	CodeNoMembership    = "no_membership"
	CodeAccountInactive = "account_inactive"
	CodeMFARequired     = "mfa_required"
)

// Resolver maps a verified identity to a principal on every request.
type Resolver struct {
	q           db.DBTX
	mfaRequired bool
}

// NewResolver builds a resolver. With mfaRequired, roles that need a second
// factor are refused on aal1 sessions.
func NewResolver(q db.DBTX, mfaRequired bool) *Resolver {
	return &Resolver{q: q, mfaRequired: mfaRequired}
}

// MFARequired reports whether MFA is enforced.
func (r *Resolver) MFARequired() bool { return r.mfaRequired }

// Resolve returns the caller's principal or a 403 with a stable code. An
// active actor wins over deactivated ones held by the same subject.
func (r *Resolver) Resolve(ctx context.Context, id *Identity) (*Principal, error) {
	p, err := r.Member(ctx, id)
	if err != nil {
		return nil, err
	}
	if r.mfaRequired && p.Role.RequiresMFA() && id.AAL != "aal2" {
		return nil, apperr.Forbidden("this role needs two-factor sign-in; complete it to continue").
			WithCode(CodeMFARequired)
	}
	return p, nil
}

// Member is Resolve without the second-factor gate. Use it only to describe
// the caller back to them (the invitation-accept response, which tells the
// client to enrol a factor); never to authorise an action.
func (r *Resolver) Member(ctx context.Context, id *Identity) (*Principal, error) {
	p, active, err := r.lookup(ctx, id.Subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.Forbidden("your account is not a member of any organisation yet; ask for an invitation").
			WithCode(CodeNoMembership)
	}
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, apperr.Forbidden("your access has been removed; contact your organisation's administrator").
			WithCode(CodeAccountInactive)
	}
	p.Identity = id
	return p, nil
}

func (r *Resolver) lookup(ctx context.Context, subject string) (*Principal, bool, error) {
	p := &Principal{}
	var name, email *string
	var actorActive, orgActive bool
	err := r.q.QueryRow(ctx, `
		SELECT a.id, a.organisation_id, o.kind, o.legal_name, a.role, a.is_active, o.is_active,
		       pt.display_name, pt.contact_email
		  FROM registry.actor a
		  JOIN registry.organisation o ON o.id = a.organisation_id
		  LEFT JOIN pii.party pt ON pt.id = a.party_id
		 WHERE a.external_subject = $1 AND a.kind = 'user'
		 ORDER BY a.is_active DESC, a.updated_at DESC
		 LIMIT 1`, subject).
		Scan(&p.ActorID, &p.OrgID, &p.OrgKind, &p.OrgName, &p.Role, &actorActive, &orgActive, &name, &email)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, false, err
		}
		return nil, false, fmt.Errorf("resolve principal: %w", err)
	}
	if name != nil {
		p.DisplayName = *name
	}
	if email != nil {
		p.Email = *email
	}
	return p, actorActive && orgActive, nil
}

// HasMembership reports whether subject already holds an active actor.
func (r *Resolver) HasMembership(ctx context.Context, subject string) (bool, error) {
	_, active, err := r.lookup(ctx, subject)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return active, err
}
