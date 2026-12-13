package iam

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/mail"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// InvitationTTL is how long a join link works.
const InvitationTTL = 7 * 24 * time.Hour

// Invitation is an invitation as administrators see it.
type Invitation struct {
	ID             uuid.UUID  `json:"id"`
	OrganisationID uuid.UUID  `json:"organisationId"`
	Email          *string    `json:"email"`
	Role           auth.Role  `json:"role"`
	Status         string     `json:"status"`
	InvitedBy      *string    `json:"invitedBy"`
	CreatedAt      time.Time  `json:"createdAt"`
	ExpiresAt      time.Time  `json:"expiresAt"`
	AcceptedAt     *time.Time `json:"acceptedAt"`
	RevokedAt      *time.Time `json:"revokedAt"`
}

// InvitationCreated carries the join path, shown once.
type InvitationCreated struct {
	Invitation Invitation `json:"invitation"`
	JoinPath   string     `json:"joinPath"`
}

const invitationSelect = `SELECT i.id, i.organisation_id, i.email_normalised, i.role,
	       CASE WHEN i.accepted_at IS NOT NULL THEN 'accepted'
	            WHEN i.revoked_at IS NOT NULL THEN 'revoked'
	            WHEN i.expires_at <= now() THEN 'expired'
	            ELSE 'pending' END AS status,
	       pt.display_name, i.created_at, i.expires_at, i.accepted_at, i.revoked_at
	  FROM iam.invitation i
	  JOIN registry.actor ia ON ia.id = i.invited_by
	  LEFT JOIN pii.party pt ON pt.id = ia.party_id`

func scanInvitation(r pgx.Row) (Invitation, error) {
	var x Invitation
	err := r.Scan(&x.ID, &x.OrganisationID, &x.Email, &x.Role, &x.Status, &x.InvitedBy, &x.CreatedAt, &x.ExpiresAt,
		&x.AcceptedAt, &x.RevokedAt)
	return x, err
}

var invitationStatuses = []string{"pending", "accepted", "revoked", "expired"}

// ListInvitations lists an organisation's invitations, newest first.
func (s *Service) ListInvitations(ctx context.Context, p *auth.Principal, org uuid.UUID, status string, pp page.Params) (page.Page[Invitation], error) {
	if err := manageScope(p, org); err != nil {
		return page.Page[Invitation]{}, err
	}
	if status != "" && !slices.Contains(invitationStatuses, status) {
		return page.Page[Invitation]{}, apperr.BadRequest("unknown status")
	}
	if _, err := s.getOrg(ctx, s.pool, org); err != nil {
		return page.Page[Invitation]{}, err
	}
	var k createdKey
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Invitation]{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT * FROM (`+invitationSelect+`
	 WHERE i.organisation_id = $1 AND (NOT $2::boolean OR (i.created_at, i.id) < ($3, $4))) x
	 WHERE ($5 = '' OR x.status = $5)
	 ORDER BY x.created_at DESC, x.id DESC LIMIT $6`, org, has, k.At, k.ID, status, pp.Fetch())
	if err != nil {
		return page.Page[Invitation]{}, err
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Invitation, error) { return scanInvitation(r) })
	if err != nil {
		return page.Page[Invitation]{}, err
	}
	return page.Build(l, pp, func(x Invitation) any { return createdKey{At: x.CreatedAt, ID: x.ID} }), nil
}

// CreateInvitation invites an email into org with a role. The raw token is
// returned once, inside the join path; only its SHA-256 is stored.
func (s *Service) CreateInvitation(ctx context.Context, p *auth.Principal, org uuid.UUID, email string, role auth.Role) (*InvitationCreated, error) {
	if err := manageScope(p, org); err != nil {
		return nil, err
	}
	email = NormaliseEmail(email)
	var fields []apperr.FieldError
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email || len(email) > 254 || !strings.Contains(email, "@") {
		fields = append(fields, apperr.FieldError{Field: "email", Message: "enter a valid email address"})
	}
	if !role.Valid() {
		fields = append(fields, apperr.FieldError{Field: "role", Message: "choose a role"})
	}
	if len(fields) > 0 {
		return nil, apperr.Fields(fields...)
	}
	token, hash, err := newToken()
	if err != nil {
		return nil, err
	}
	var out *InvitationCreated
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var kind string
		var active bool
		err := tx.QueryRow(ctx, `SELECT kind, is_active FROM registry.organisation WHERE id = $1`, org).Scan(&kind, &active)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("organisation not found")
		}
		if err != nil {
			return err
		}
		if !active {
			return apperr.Conflict("this organisation is deactivated; reactivate it before inviting")
		}
		if !roleFits(role, kind) {
			return apperr.Fields(apperr.FieldError{Field: "role", Message: "this role cannot be held in this organisation"})
		}
		var member bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM registry.actor a JOIN pii.party pt ON pt.id = a.party_id
		                             WHERE a.organisation_id = $1 AND a.is_active AND pt.contact_email = $2)`, org, email).Scan(&member); err != nil {
			return err
		}
		if member {
			return apperr.Conflict("this person is already a member").WithCode(CodeAlreadyMember)
		}
		// A lapsed invitation for the same email would block the new one.
		if _, err := tx.Exec(ctx, `UPDATE iam.invitation SET revoked_at = now()
		                            WHERE organisation_id = $1 AND email_normalised = $2
		                              AND accepted_at IS NULL AND revoked_at IS NULL AND expires_at <= now()`, org, email); err != nil {
			return err
		}
		id := ids.New()
		now := time.Now().UTC().Truncate(time.Microsecond)
		_, err = tx.Exec(ctx, `INSERT INTO iam.invitation (id, organisation_id, email_normalised, role, token_hash, invited_by, created_at, expires_at)
		                        VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, id, org, email, string(role), hash[:], p.ActorID, now, now.Add(InvitationTTL))
		if db.ConstraintName(err) == "invitation_pending_uq" {
			return apperr.Conflict("an invitation for this email is already pending; revoke it to send a new one")
		}
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, &p.ActorID, "invitation.create", &org, "invitation", &id, map[string]any{"role": role}); err != nil {
			return err
		}
		inv, err := scanInvitation(tx.QueryRow(ctx, invitationSelect+` WHERE i.id = $1`, id))
		if err != nil {
			return err
		}
		out = &InvitationCreated{Invitation: inv, JoinPath: "/join/" + token}
		return nil
	})
	return out, err
}

// RevokeInvitation revokes a pending invitation.
func (s *Service) RevokeInvitation(ctx context.Context, p *auth.Principal, org, id uuid.UUID) (*Invitation, error) {
	if err := manageScope(p, org); err != nil {
		return nil, err
	}
	var out Invitation
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		inv, err := scanInvitation(tx.QueryRow(ctx, invitationSelect+` WHERE i.id = $1 AND i.organisation_id = $2 FOR UPDATE OF i`, id, org))
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("invitation not found")
		}
		if err != nil {
			return err
		}
		if inv.Status == "accepted" {
			return apperr.Conflict("this invitation was already used; remove the member instead")
		}
		if inv.RevokedAt == nil {
			if _, err := tx.Exec(ctx, `UPDATE iam.invitation SET revoked_at = now(), revoked_by = $2 WHERE id = $1`, id, p.ActorID); err != nil {
				return err
			}
			if err := audit(ctx, tx, &p.ActorID, "invitation.revoke", &org, "invitation", &id, nil); err != nil {
				return err
			}
		}
		out, err = scanInvitation(tx.QueryRow(ctx, invitationSelect+` WHERE i.id = $1`, id))
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// Preview is what an invitation link shows before signing in.
type Preview struct {
	OrganisationName string    `json:"organisationName"`
	Role             auth.Role `json:"role"`
	EmailMasked      string    `json:"emailMasked"`
	ExpiresAt        time.Time `json:"expiresAt"`
}

var errBadInvitation = apperr.NotFound("this invitation link is not valid any more; ask for a new one").WithCode(CodeInvitationBad)

// LookupInvitation describes a pending invitation by its raw token.
func (s *Service) LookupInvitation(ctx context.Context, token string) (*Preview, error) {
	h, ok := hashToken(token)
	if !ok {
		return nil, errBadInvitation
	}
	var pv Preview
	var email string
	err := s.pool.QueryRow(ctx, `
		SELECT o.legal_name, i.role, i.email_normalised, i.expires_at
		  FROM iam.invitation i JOIN registry.organisation o ON o.id = i.organisation_id
		 WHERE i.token_hash = $1 AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()
		   AND o.is_active AND i.email_normalised IS NOT NULL`, h[:]).Scan(&pv.OrganisationName, &pv.Role, &email, &pv.ExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errBadInvitation
	}
	if err != nil {
		return nil, err
	}
	pv.EmailMasked = MaskEmail(email)
	return &pv, nil
}

// AcceptInvitation makes the token's verified identity a member of the
// invited organisation, in one transaction, and returns the actor id.
func (s *Service) AcceptInvitation(ctx context.Context, id *auth.Identity, token, displayName string) (uuid.UUID, error) {
	displayName = strings.TrimSpace(displayName)
	if displayName == "" || utf8.RuneCountInString(displayName) > 200 {
		return uuid.Nil, apperr.Fields(apperr.FieldError{Field: "displayName", Message: "give your name (max 200 characters)"})
	}
	h, ok := hashToken(token)
	if !ok {
		return uuid.Nil, errBadInvitation
	}
	var actorID uuid.UUID
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var invID, org uuid.UUID
		var email, role string
		err := tx.QueryRow(ctx, `
			SELECT i.id, i.organisation_id, i.email_normalised, i.role
			  FROM iam.invitation i JOIN registry.organisation o ON o.id = i.organisation_id
			 WHERE i.token_hash = $1 AND i.accepted_at IS NULL AND i.revoked_at IS NULL AND i.expires_at > now()
			   AND o.is_active AND i.email_normalised IS NOT NULL
			 FOR UPDATE OF i`, h[:]).Scan(&invID, &org, &email, &role)
		if errors.Is(err, pgx.ErrNoRows) {
			return errBadInvitation
		}
		if err != nil {
			return err
		}
		// Prefer the identity provider's own user table when it is in this
		// database (migration 00021): token claims can carry user-writable
		// metadata. Fall back to the verified token only when there is no
		// such source.
		tokenEmail, verified := NormaliseEmail(id.Email), id.EmailVerified
		var hasSource, confirmed bool
		var idpEmail *string
		if err := tx.QueryRow(ctx, `SELECT has_source, email, confirmed FROM iam.idp_email_status($1)`, id.Subject).
			Scan(&hasSource, &idpEmail, &confirmed); err != nil {
			return err
		}
		if hasSource {
			verified = confirmed && idpEmail != nil
			if idpEmail != nil {
				tokenEmail = NormaliseEmail(*idpEmail)
			}
		}
		if !verified {
			return apperr.Forbidden("confirm your email address, then open the invitation again").WithCode(CodeEmailNotVerified)
		}
		if tokenEmail != email {
			return apperr.Forbidden("this invitation was sent to a different email address; sign in with that address").
				WithCode(CodeEmailMismatch)
		}
		var existing *uuid.UUID
		var existingOrg uuid.UUID
		var existingActive bool
		err = tx.QueryRow(ctx, `SELECT id, organisation_id, is_active FROM registry.actor
		                         WHERE external_subject = $1 ORDER BY is_active DESC, (organisation_id = $2) DESC LIMIT 1`,
			id.Subject, org).Scan(&existing, &existingOrg, &existingActive)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if existing != nil && existingActive {
			return apperr.Conflict("you are already a member of an organisation; one account belongs to one organisation").
				WithCode(CodeAlreadyMember)
		}
		if existing != nil && existingOrg == org {
			// Coming back to an organisation that removed them: reactivate
			// the same actor so their history stays on one id.
			actorID = *existing
			if _, err := tx.Exec(ctx, `UPDATE registry.actor SET is_active = true, role = $2 WHERE id = $1`, actorID, role); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE pii.party SET display_name = $2, name_normalised = upper($2), contact_email = $3
			                            WHERE id = (SELECT party_id FROM registry.actor WHERE id = $1) AND erased_at IS NULL`,
				actorID, displayName, email); err != nil {
				return err
			}
		} else {
			partyID := ids.New()
			actorID = ids.New()
			if _, err := tx.Exec(ctx, `INSERT INTO pii.party (id, kind, display_name, name_normalised, contact_email)
			                            VALUES ($1,'individual',$2,upper($2),$3)`, partyID, displayName, email); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO registry.actor (id, organisation_id, kind, role, external_subject, party_id)
			                            VALUES ($1,$2,'user',$3,$4,$5)`, actorID, org, role, id.Subject, partyID); err != nil {
				if db.ConstraintName(err) == "actor_active_subject_uq" {
					return apperr.Conflict("you are already a member of an organisation").WithCode(CodeAlreadyMember)
				}
				return err
			}
		}
		// Single use. The email is scrubbed: the member's party row holds it now.
		if _, err := tx.Exec(ctx, `UPDATE iam.invitation SET accepted_at = now(), accepted_actor_id = $2,
		                                   email_normalised = NULL, scrubbed_at = now() WHERE id = $1`, invID, actorID); err != nil {
			return err
		}
		return audit(ctx, tx, &actorID, "invitation.accept", &org, "invitation", &invID, map[string]any{"role": role})
	})
	return actorID, err
}

// ScrubLapsedInvitations removes the email from invitations that lapsed or
// were revoked more than 30 days ago (data minimisation).
func (s *Service) ScrubLapsedInvitations(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE iam.invitation SET email_normalised = NULL, scrubbed_at = now()
		 WHERE email_normalised IS NOT NULL
		   AND ((revoked_at IS NOT NULL AND revoked_at < now() - interval '30 days')
		        OR (accepted_at IS NULL AND expires_at < now() - interval '30 days'))`)
	return tag.RowsAffected(), err
}

func newToken() (string, [32]byte, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", [32]byte{}, err
	}
	t := base64.RawURLEncoding.EncodeToString(b)
	return t, sha256.Sum256([]byte(t)), nil
}

// hashToken validates the shape of a raw token (43 base64url characters)
// before hashing, so junk never reaches the database.
func hashToken(t string) ([32]byte, bool) {
	if len(t) != 43 {
		return [32]byte{}, false
	}
	if _, err := base64.RawURLEncoding.DecodeString(t); err != nil {
		return [32]byte{}, false
	}
	return sha256.Sum256([]byte(t)), true
}

// MaskEmail shows enough of an address to recognise it: "r•••@e•••.com".
func MaskEmail(e string) string {
	local, domain, ok := strings.Cut(e, "@")
	if !ok || local == "" || domain == "" {
		return "•••"
	}
	mask := func(s string) string {
		r := []rune(s)
		return string(r[0]) + "•••"
	}
	host, tld := domain, ""
	if i := strings.LastIndex(domain, "."); i > 0 {
		host, tld = domain[:i], domain[i:]
	}
	return mask(local) + "@" + mask(host) + tld
}
