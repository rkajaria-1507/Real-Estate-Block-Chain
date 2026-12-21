// Package auth verifies identity-provider tokens and makes authorisation
// decisions.
//
// Authentication: the API accepts only `Authorization: Bearer <JWT>` issued
// by the identity provider (Supabase Auth, ADR 0008), verified against its
// JWKS (jwt.go). The token's subject is mapped to registry.actor on every
// request (resolver.go), so deactivating a member takes effect immediately,
// not when the token expires.
//
// Authorisation is role-based and checked in services, not only in handlers:
// a handler forgetting a check must not expose data. Organisation scoping
// (which rows a principal may see) is done in each service's queries.
package auth

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
)

// Role is an actor role (registry.actor.role).
type Role string

// Roles.
const (
	RoleCustomerAdmin    Role = "customer_admin"
	RoleCustomerMember   Role = "customer_member"
	RolePlatformAdmin    Role = "platform_admin"
	RolePlatformReviewer Role = "platform_reviewer"
	RolePlatformSourcer  Role = "platform_sourcer"
)

// Valid reports whether r is a role a person can hold.
func (r Role) Valid() bool {
	switch r {
	case RoleCustomerAdmin, RoleCustomerMember, RolePlatformAdmin, RolePlatformReviewer, RolePlatformSourcer:
		return true
	}
	return false
}

// IsPlatform reports whether r is a platform staff role.
func (r Role) IsPlatform() bool {
	return r == RolePlatformAdmin || r == RolePlatformReviewer || r == RolePlatformSourcer
}

// IsAdmin reports whether r administers its organisation's members.
func (r Role) IsAdmin() bool { return r == RoleCustomerAdmin || r == RolePlatformAdmin }

// RequiresMFA reports whether r must sign in with a second factor (doc 10 s3).
func (r Role) RequiresMFA() bool { return r.IsPlatform() || r == RoleCustomerAdmin }

// Permission is a capability checked by services.
type Permission string

// Permissions.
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
	PermOrgManage        Permission = "org.manage"
	PermAccessRequests   Permission = "access_requests.manage"
	PermPlatformReadAll  Permission = "platform.read_all"
	PermUpload           Permission = "upload.create"
	PermBillingView      Permission = "billing.view"     // see the organisation's credits
	PermBillingPurchase  Permission = "billing.purchase" // buy credits for the organisation
	PermBillingManage    Permission = "billing.manage"   // staff: grant, adjust, set packs, see any organisation
)

var rolePerms = map[Role][]Permission{
	RoleCustomerMember: {PermPropertyAdd, PermSubmissionCreate, PermSearchCreate, PermDocumentUnlock, PermUpload,
		PermBillingView},
	RoleCustomerAdmin: {PermPropertyAdd, PermSubmissionCreate, PermSearchCreate, PermDocumentUnlock, PermUpload,
		PermOrgMembersManage, PermBillingView, PermBillingPurchase},
	RolePlatformReviewer: {PermReviewWork, PermLedgerView, PermPlatformReadAll},
	RolePlatformSourcer:  {PermSearchWork, PermDocumentIngest, PermLedgerView, PermPlatformReadAll, PermUpload},
	RolePlatformAdmin: {PermReviewWork, PermSearchWork, PermDocumentIngest, PermLedgerView,
		PermPlatformReadAll, PermOrgMembersManage, PermOrgManage, PermAccessRequests, PermUpload, PermBillingManage},
}

// Principal is the authenticated caller.
type Principal struct {
	ActorID     uuid.UUID
	OrgID       uuid.UUID
	OrgKind     string
	OrgName     string
	Role        Role
	DisplayName string
	Email       string // from pii.party; may be empty
	Identity    *Identity
}

// AAL returns the session's assurance level ("aal1" when unknown).
func (p *Principal) AAL() string {
	if p == nil || p.Identity == nil || p.Identity.AAL == "" {
		return "aal1"
	}
	return p.Identity.AAL
}

// Can reports whether the principal holds a permission.
func (p *Principal) Can(perm Permission) bool {
	if p == nil {
		return false
	}
	return slices.Contains(rolePerms[p.Role], perm)
}

// Permissions lists what the principal may do, for GET /me.
func (p *Principal) Permissions() []Permission {
	if p == nil {
		return nil
	}
	return slices.Clone(rolePerms[p.Role])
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

type ctxKey int

const (
	principalKey ctxKey = iota
	identityKey
)

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, principalKey, p)
}

// FromContext returns the principal in ctx, or nil.
func FromContext(ctx context.Context) *Principal {
	p, _ := ctx.Value(principalKey).(*Principal)
	return p
}

// WithIdentity stores a verified token identity in ctx.
func WithIdentity(ctx context.Context, id *Identity) context.Context {
	return context.WithValue(ctx, identityKey, id)
}

// IdentityFrom returns the verified identity in ctx, or nil.
func IdentityFrom(ctx context.Context) *Identity {
	id, _ := ctx.Value(identityKey).(*Identity)
	return id
}
