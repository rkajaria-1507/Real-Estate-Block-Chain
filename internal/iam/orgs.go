package iam

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// Organisation is an organisation as the API shows it.
type Organisation struct {
	ID          uuid.UUID `json:"id"`
	Kind        string    `json:"kind"`
	LegalName   string    `json:"legalName"`
	ShortCode   string    `json:"shortCode"`
	IsActive    bool      `json:"isActive"`
	CreatedAt   time.Time `json:"createdAt"`
	MemberCount int       `json:"memberCount"`
}

const orgSelect = `SELECT o.id, o.kind, o.legal_name, o.short_code, o.is_active, o.created_at,
	       (SELECT count(*) FROM registry.actor a WHERE a.organisation_id = o.id AND a.is_active AND a.kind = 'user')
	  FROM registry.organisation o`

func scanOrg(r pgx.Row) (Organisation, error) {
	var o Organisation
	err := r.Scan(&o.ID, &o.Kind, &o.LegalName, &o.ShortCode, &o.IsActive, &o.CreatedAt, &o.MemberCount)
	return o, err
}

type createdKey struct {
	At time.Time `json:"a"`
	ID uuid.UUID `json:"i"`
}

// ListOrganisations lists organisations, newest first (platform admins).
func (s *Service) ListOrganisations(ctx context.Context, p *auth.Principal, q string, pp page.Params) (page.Page[Organisation], error) {
	if err := p.Require(auth.PermOrgManage); err != nil {
		return page.Page[Organisation]{}, err
	}
	var k createdKey
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Organisation]{}, err
	}
	q = strings.TrimSpace(q)
	if len(q) > 100 {
		return page.Page[Organisation]{}, apperr.BadRequest("search text is too long")
	}
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q) + "%"
	rows, err := s.pool.Query(ctx, orgSelect+`
	 WHERE ($1 = '' OR o.legal_name ILIKE $2 OR o.short_code ILIKE $2)
	   AND (NOT $3::boolean OR (o.created_at, o.id) < ($4, $5))
	 ORDER BY o.created_at DESC, o.id DESC LIMIT $6`, q, like, has, k.At, k.ID, pp.Fetch())
	if err != nil {
		return page.Page[Organisation]{}, err
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Organisation, error) { return scanOrg(r) })
	if err != nil {
		return page.Page[Organisation]{}, err
	}
	return page.Build(l, pp, func(o Organisation) any { return createdKey{At: o.CreatedAt, ID: o.ID} }), nil
}

// GetOrganisation returns an organisation: any for platform admins, the
// caller's own for everyone else.
func (s *Service) GetOrganisation(ctx context.Context, p *auth.Principal, id uuid.UUID) (*Organisation, error) {
	if !p.Can(auth.PermOrgManage) && p.OrgID != id {
		return nil, apperr.NotFound("organisation not found")
	}
	return s.getOrg(ctx, s.pool, id)
}

func (s *Service) getOrg(ctx context.Context, q db.DBTX, id uuid.UUID) (*Organisation, error) {
	o, err := scanOrg(q.QueryRow(ctx, orgSelect+` WHERE o.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("organisation not found")
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// OrganisationInput creates a customer organisation.
type OrganisationInput struct {
	Kind      string  `json:"kind"`
	LegalName string  `json:"legalName"`
	ShortCode *string `json:"shortCode"`
}

var (
	customerKinds  = map[string]bool{"lender": true, "law_firm": true, "broker": true, "government": true, "developer": true, "individual": true}
	shortCodeRe    = regexp.MustCompile(`^[A-Z0-9_]{2,20}$`)
	shortCodeClean = regexp.MustCompile(`[^A-Z0-9]+`)
)

// CreateOrganisation adds a customer organisation (platform admins).
func (s *Service) CreateOrganisation(ctx context.Context, p *auth.Principal, in OrganisationInput) (*Organisation, error) {
	if err := p.Require(auth.PermOrgManage); err != nil {
		return nil, err
	}
	in.LegalName = strings.TrimSpace(in.LegalName)
	var fields []apperr.FieldError
	if !customerKinds[in.Kind] {
		fields = append(fields, apperr.FieldError{Field: "kind", Message: "choose the kind of organisation"})
	}
	if in.LegalName == "" || len(in.LegalName) > 200 {
		fields = append(fields, apperr.FieldError{Field: "legalName", Message: "give the legal name (max 200 characters)"})
	}
	id := ids.New()
	code := ShortCode(in.LegalName, id)
	if in.ShortCode != nil {
		code = strings.TrimSpace(*in.ShortCode)
		if !shortCodeRe.MatchString(code) {
			fields = append(fields, apperr.FieldError{Field: "shortCode", Message: "short code is 2 to 20 capital letters, digits or _"})
		}
	}
	if len(fields) > 0 {
		return nil, apperr.Fields(fields...)
	}
	var out *Organisation
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO registry.organisation (id, kind, legal_name, short_code) VALUES ($1,$2,$3,$4)`,
			id, in.Kind, in.LegalName, code)
		if db.PgCode(err) == db.CodeUniqueViolation {
			return apperr.Conflict("the short code %s is already taken", code)
		}
		if err != nil {
			return err
		}
		if err := audit(ctx, tx, &p.ActorID, "organisation.create", &id, "organisation", &id, map[string]any{"kind": in.Kind}); err != nil {
			return err
		}
		out, err = s.getOrg(ctx, tx, id)
		return err
	})
	return out, err
}

// SetOrganisationActive deactivates or reactivates an organisation
// (platform admins). Deactivation cuts every member off at their next
// request. The platform organisation cannot be deactivated.
func (s *Service) SetOrganisationActive(ctx context.Context, p *auth.Principal, id uuid.UUID, active bool) (*Organisation, error) {
	if err := p.Require(auth.PermOrgManage); err != nil {
		return nil, err
	}
	var out *Organisation
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var kind string
		err := tx.QueryRow(ctx, `SELECT kind FROM registry.organisation WHERE id = $1 FOR UPDATE`, id).Scan(&kind)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("organisation not found")
		}
		if err != nil {
			return err
		}
		if kind == "platform" && !active {
			return apperr.Conflict("the platform organisation cannot be deactivated").WithCode(CodeSelfAction)
		}
		tag, err := tx.Exec(ctx, `UPDATE registry.organisation SET is_active = $2 WHERE id = $1 AND is_active <> $2`, id, active)
		if err != nil {
			return err
		}
		if tag.RowsAffected() > 0 {
			action := "organisation.deactivate"
			if active {
				action = "organisation.reactivate"
			}
			if err := audit(ctx, tx, &p.ActorID, action, &id, "organisation", &id, nil); err != nil {
				return err
			}
		}
		out, err = s.getOrg(ctx, tx, id)
		return err
	})
	return out, err
}

// ShortCode derives a unique-enough code from a name: up to 12 characters of
// the name plus 6 from the random tail of the id.
func ShortCode(name string, id uuid.UUID) string {
	base := strings.Trim(shortCodeClean.ReplaceAllString(strings.ToUpper(name), "_"), "_")
	if len(base) > 12 {
		base = strings.TrimRight(base[:12], "_")
	}
	if len(base) < 2 {
		base = "ORG"
	}
	return base + "_" + strings.ToUpper(id.String()[30:36])
}
