// Package auth handles login, sessions and authorisation decisions.
//
// Authorisation is role-based and checked in services, not only in handlers:
// a handler forgetting a check must not expose data. Organisation scoping
// (which rows a principal may see) is done in each service's queries.
package auth

import (
	"context"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
)

// Role is an actor role (registry.actor.role).
type Role string

const (
	RoleCustomerAdmin    Role = "customer_admin"
	RoleCustomerMember   Role = "customer_member"
	RolePlatformAdmin    Role = "platform_admin"
	RolePlatformReviewer Role = "platform_reviewer"
	RolePlatformSourcer  Role = "platform_sourcer"
)

// Permission is a capability checked by services.
type Permission string

const (
	PermPropertyAdd      Permission = "property.add"
	PermSubmissionCreate Permission = "submission.create"
	PermSearchCreate     Permission = "search.create"
	PermDocumentUnlock   Permission = "document.unlock"
	PermReviewWork       Permission = "review.work"
	PermSearchWork       Permission = "search.work"
	PermDocumentIngest   Permission = "document.ingest"
	PermLedgerView       Permission = "ledger.view"
	PermOrgMembersManage Permission = "org.members.manage"
	PermPlatformReadAll  Permission = "platform.read_all"
)

var rolePerms = map[Role][]Permission{
	RoleCustomerMember:   {PermPropertyAdd, PermSubmissionCreate, PermSearchCreate, PermDocumentUnlock},
	RoleCustomerAdmin:    {PermPropertyAdd, PermSubmissionCreate, PermSearchCreate, PermDocumentUnlock, PermOrgMembersManage},
	RolePlatformReviewer: {PermReviewWork, PermLedgerView, PermPlatformReadAll},
	RolePlatformSourcer:  {PermSearchWork, PermDocumentIngest, PermLedgerView, PermPlatformReadAll},
	RolePlatformAdmin: {PermReviewWork, PermSearchWork, PermDocumentIngest, PermLedgerView,
		PermPlatformReadAll, PermOrgMembersManage},
}

// Principal is the authenticated caller.
type Principal struct {
	ActorID     uuid.UUID
	OrgID       uuid.UUID
	OrgKind     string
	OrgName     string
	Role        Role
	DisplayName string
	Email       string
}

// Can reports whether the principal holds a permission.
func (p *Principal) Can(perm Permission) bool {
	if p == nil {
		return false
	}
	for _, q := range rolePerms[p.Role] {
		if q == perm {
			return true
		}
	}
	return false
}

// IsPlatform reports whether the principal is platform staff.
func (p *Principal) IsPlatform() bool { return p != nil && p.OrgKind == "platform" }

// Require returns a Forbidden error unless the principal holds perm.
func (p *Principal) Require(perm Permission) error {
	if p == nil {
		return apperr.Unauthenticated()
	}
	if !p.Can(perm) {
		return apperr.Forbidden("you do not have permission to do this")
	}
	return nil
}

type ctxKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// FromContext returns the principal in ctx, or nil.
func FromContext(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}
