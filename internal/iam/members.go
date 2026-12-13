package iam

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// Member is a person in an organisation.
type Member struct {
	ActorID     uuid.UUID `json:"actorId"`
	DisplayName string    `json:"displayName"`
	Email       *string   `json:"email"`
	Role        auth.Role `json:"role"`
	IsActive    bool      `json:"isActive"`
	CreatedAt   time.Time `json:"createdAt"`
	IsSelf      bool      `json:"isSelf"`
}

const memberSelect = `SELECT a.id, COALESCE(pt.display_name, '(erased)'), pt.contact_email, a.role, a.is_active, a.created_at
	  FROM registry.actor a LEFT JOIN pii.party pt ON pt.id = a.party_id`

func scanMember(r pgx.Row, self uuid.UUID) (Member, error) {
	var m Member
	err := r.Scan(&m.ActorID, &m.DisplayName, &m.Email, &m.Role, &m.IsActive, &m.CreatedAt)
	m.IsSelf = m.ActorID == self
	return m, err
}

// ListMembers lists an organisation's people, oldest first.
func (s *Service) ListMembers(ctx context.Context, p *auth.Principal, org uuid.UUID, pp page.Params) (page.Page[Member], error) {
	if err := manageScope(p, org); err != nil {
		return page.Page[Member]{}, err
	}
	if _, err := s.getOrg(ctx, s.pool, org); err != nil {
		return page.Page[Member]{}, err
	}
	var k createdKey
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Member]{}, err
	}
	rows, err := s.pool.Query(ctx, memberSelect+`
	 WHERE a.organisation_id = $1 AND a.kind = 'user'
	   AND (NOT $2::boolean OR (a.created_at, a.id) > ($3, $4))
	 ORDER BY a.created_at, a.id LIMIT $5`, org, has, k.At, k.ID, pp.Fetch())
	if err != nil {
		return page.Page[Member]{}, err
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Member, error) { return scanMember(r, p.ActorID) })
	if err != nil {
		return page.Page[Member]{}, err
	}
	return page.Build(l, pp, func(m Member) any { return createdKey{At: m.CreatedAt, ID: m.ActorID} }), nil
}

// lockAdmins locks the organisation's active admins and returns how many
// there are. Two admins demoting each other at once serialise here, so the
// last-admin rule cannot be raced.
func lockAdmins(ctx context.Context, tx pgx.Tx, org uuid.UUID) (int, error) {
	rows, err := tx.Query(ctx, `SELECT id FROM registry.actor
	                             WHERE organisation_id = $1 AND is_active AND role IN ('customer_admin','platform_admin')
	                             ORDER BY id FOR UPDATE`, org)
	if err != nil {
		return 0, err
	}
	l, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return len(l), err
}

func (s *Service) loadMember(ctx context.Context, tx pgx.Tx, p *auth.Principal, org, actor uuid.UUID) (Member, string, error) {
	var orgKind string
	err := tx.QueryRow(ctx, `SELECT kind FROM registry.organisation WHERE id = $1`, org).Scan(&orgKind)
	if errors.Is(err, pgx.ErrNoRows) {
		return Member{}, "", apperr.NotFound("organisation not found")
	}
	if err != nil {
		return Member{}, "", err
	}
	m, err := scanMember(tx.QueryRow(ctx, memberSelect+` WHERE a.id = $1 AND a.organisation_id = $2 AND a.kind = 'user' FOR UPDATE OF a`,
		actor, org), p.ActorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Member{}, "", apperr.NotFound("member not found")
	}
	return m, orgKind, err
}

// UpdateMemberRole changes a member's role.
func (s *Service) UpdateMemberRole(ctx context.Context, p *auth.Principal, org, actor uuid.UUID, role auth.Role) (*Member, error) {
	if err := manageScope(p, org); err != nil {
		return nil, err
	}
	if actor == p.ActorID {
		return nil, apperr.Conflict("you cannot change your own role; ask another administrator").WithCode(CodeSelfAction)
	}
	var out Member
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		admins, err := lockAdmins(ctx, tx, org)
		if err != nil {
			return err
		}
		m, orgKind, err := s.loadMember(ctx, tx, p, org, actor)
		if err != nil {
			return err
		}
		if !roleFits(role, orgKind) {
			return apperr.Fields(apperr.FieldError{Field: "role", Message: "this role cannot be held in this organisation"})
		}
		if !m.IsActive {
			return apperr.Conflict("this member's access was removed; invite them again instead")
		}
		if m.Role.IsAdmin() && !role.IsAdmin() && admins <= 1 {
			return apperr.Conflict("an organisation needs at least one administrator").WithCode(CodeLastAdmin)
		}
		if m.Role != role {
			if _, err := tx.Exec(ctx, `UPDATE registry.actor SET role = $2 WHERE id = $1`, actor, string(role)); err != nil {
				return err
			}
			if err := audit(ctx, tx, &p.ActorID, "member.role_change", &org, "actor", &actor,
				map[string]any{"from": m.Role, "to": role}); err != nil {
				return err
			}
		}
		m.Role = role
		out = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// DeactivateMember removes a member's access immediately.
func (s *Service) DeactivateMember(ctx context.Context, p *auth.Principal, org, actor uuid.UUID) (*Member, error) {
	if err := manageScope(p, org); err != nil {
		return nil, err
	}
	if actor == p.ActorID {
		return nil, apperr.Conflict("you cannot remove yourself; ask another administrator").WithCode(CodeSelfAction)
	}
	var out Member
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		admins, err := lockAdmins(ctx, tx, org)
		if err != nil {
			return err
		}
		m, _, err := s.loadMember(ctx, tx, p, org, actor)
		if err != nil {
			return err
		}
		if m.IsActive {
			if m.Role.IsAdmin() && admins <= 1 {
				return apperr.Conflict("an organisation needs at least one administrator").WithCode(CodeLastAdmin)
			}
			if _, err := tx.Exec(ctx, `UPDATE registry.actor SET is_active = false WHERE id = $1`, actor); err != nil {
				return err
			}
			if err := audit(ctx, tx, &p.ActorID, "member.deactivate", &org, "actor", &actor, map[string]any{"role": m.Role}); err != nil {
				return err
			}
		}
		m.IsActive = false
		out = m
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}
