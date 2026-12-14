// Package iam manages organisations, their members, invitations, access
// requests from the public site, and the audit trail of privileged actions.
//
// Rules (doc 10 s3):
//   - Platform admins manage every organisation; organisation admins manage
//     only their own organisation's members and invitations.
//   - Nobody changes or removes themselves, and an organisation never loses
//     its last active admin, so an organisation cannot lock itself out.
//   - Sign-up is closed: a person joins only by accepting an invitation sent
//     to their verified email.
//   - Every change is written to iam.audit_event in the same transaction.
package iam

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpx"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// Problem codes.
const (
	CodeLastAdmin        = "last_admin"
	CodeSelfAction       = "self_action"
	CodeAlreadyMember    = "already_member"
	CodeInvitationBad    = "invitation_invalid"
	CodeEmailMismatch    = "invitation_email_mismatch"
	CodeEmailNotVerified = "email_not_verified"
)

// Service implements the IAM use cases.
type Service struct {
	pool *pgxpool.Pool
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// audit writes one audit event. detail must hold ids and codes only, never
// names or emails: the audit trail outlives erasure.
func audit(ctx context.Context, q db.DBTX, actor *uuid.UUID, action string, org *uuid.UUID, targetType string,
	target *uuid.UUID, detail map[string]any) error {
	if detail == nil {
		detail = map[string]any{}
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	var rid *string
	if id := httpx.RequestID(ctx); id != "" {
		rid = &id
	}
	_, err = q.Exec(ctx, `INSERT INTO iam.audit_event (actor_id, action, organisation_id, target_type, target_id, detail, request_id)
	                      VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7)`, actor, action, org, targetType, target, string(b), rid)
	return err
}

// manageScope decides whether p may manage members and invitations of org.
// A customer admin asking about another organisation gets "not found".
func manageScope(p *auth.Principal, org uuid.UUID) error {
	if p == nil {
		return apperr.Unauthenticated()
	}
	if p.Can(auth.PermOrgManage) {
		return nil
	}
	if p.OrgID != org {
		return apperr.NotFound("organisation not found")
	}
	if !p.Can(auth.PermOrgMembersManage) {
		return apperr.Forbidden("only your organisation's administrators can do this")
	}
	return nil
}

// NormaliseEmail lower-cases and trims an email.
func NormaliseEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }

// roleFits reports whether role may be held in an organisation of kind.
func roleFits(role auth.Role, orgKind string) bool {
	if !role.Valid() {
		return false
	}
	return role.IsPlatform() == (orgKind == "platform")
}
