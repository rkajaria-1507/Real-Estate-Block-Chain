// Package property manages property units, land parcels and their public
// identifiers, and each organisation's property list.
package property

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/dates"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// Service implements property use cases.
type Service struct {
	pool         *pgxpool.Pool
	catalog      bool
	catalogKinds map[string]bool
}

// NewService builds the service. catalogSharing and catalogKinds mirror the
// document service's visibility rule, so document counts match what the
// document bank shows.
func NewService(pool *pgxpool.Pool, catalogSharing bool, catalogKinds []string) *Service {
	k := map[string]bool{}
	for _, x := range catalogKinds {
		k[x] = true
	}
	return &Service{pool: pool, catalog: catalogSharing, catalogKinds: k}
}

// Property is a property unit as shown in the portal.
type Property struct {
	ID            uuid.UUID    `json:"id"`
	Kind          string       `json:"kind"`
	Label         string       `json:"label"`
	Address       *string      `json:"address"`
	LocalityID    *uuid.UUID   `json:"localityId"`
	Locality      *string      `json:"locality"`
	LocalityPath  *string      `json:"localityPath,omitempty"`
	Provenance    string       `json:"provenance"`
	CreatedAt     time.Time    `json:"createdAt"`
	Identifiers   []Identifier `json:"identifiers"`
	DocumentCount int          `json:"documentCount"`
	sortAt        time.Time
}

// Identifier is a public number a property or its land is known by.
type Identifier struct {
	Scheme      string      `json:"scheme"`
	SchemeLabel string      `json:"schemeLabel"`
	Value       string      `json:"value"`
	Scope       string      `json:"scope"`
	ValidFrom   dates.Date  `json:"validFrom"`
	ValidTo     *dates.Date `json:"validTo"`
	OnLand      bool        `json:"onLand"` // true if it names the land parcel under the unit
}

// Locality is a ward or mouza a property can sit in.
type Locality struct {
	ID    uuid.UUID `json:"id"`
	Level string    `json:"level"`
	Label string    `json:"label"`
}

// Scheme is an identifier scheme a customer can enter.
type Scheme struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	SubjectKind string `json:"subjectKind"`
	ScopeLevel  string `json:"scopeLevel"`
}

// CreateInput is "Add New" from the portal.
type CreateInput struct {
	Kind            string     `json:"kind"`
	Label           string     `json:"label"`
	Address         string     `json:"address"`
	LocalityID      uuid.UUID  `json:"localityId"`
	IdentifierCode  string     `json:"identifierScheme"`
	IdentifierValue string     `json:"identifierValue"`
	ParentID        *uuid.UUID `json:"-"`
}

// CreateResult says whether a new property was created or an existing one
// (matched by identifier) was added to the caller's list.
type CreateResult struct {
	ID      uuid.UUID `json:"id"`
	Existed bool      `json:"existed"`
}

var allowedKinds = map[string]bool{"flat": true, "plot": true, "independent_house": true}

// Create adds a property to the caller's list.
//
// If an identifier is given and some property already holds it, the existing
// property is linked instead of creating a duplicate. Without this two
// customers adding the same flat would split its documents across two
// records, which defeats the cross-source comparison the product sells.
func (s *Service) Create(ctx context.Context, p *auth.Principal, in CreateInput) (CreateResult, error) {
	if !p.Can(auth.PermPropertyAdd) && !p.Can(auth.PermDocumentIngest) {
		return CreateResult{}, apperr.Forbidden("you do not have permission to add properties")
	}
	in.Label = strings.TrimSpace(in.Label)
	in.Address = strings.TrimSpace(in.Address)
	in.IdentifierValue = strings.TrimSpace(in.IdentifierValue)
	if !allowedKinds[in.Kind] {
		return CreateResult{}, apperr.Invalid("property type must be flat, plot or independent house")
	}
	if in.Label == "" || len(in.Label) > 200 {
		return CreateResult{}, apperr.Invalid("give the property a name (max 200 characters)")
	}
	if len(in.Address) > 500 {
		return CreateResult{}, apperr.Invalid("address is too long (max 500 characters)")
	}
	if in.LocalityID == uuid.Nil {
		return CreateResult{}, apperr.Invalid("choose a ward or mouza")
	}
	if (in.IdentifierCode == "") != (in.IdentifierValue == "") {
		return CreateResult{}, apperr.Invalid("give both the identifier type and its value, or neither")
	}

	var res CreateResult
	// Two attempts: if a concurrent request inserted the same identifier
	// between our lookup and insert, the exclusion constraint fires and the
	// second attempt finds and links that property.
	for attempt := 0; attempt < 2; attempt++ {
		err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
			var err error
			res, err = s.create(ctx, tx, p, in)
			return err
		})
		if db.PgCode(err) == db.CodeExclusionViolation && attempt == 0 {
			continue
		}
		return res, err
	}
	return res, nil
}

func (s *Service) create(ctx context.Context, tx pgx.Tx, p *auth.Principal, in CreateInput) (CreateResult, error) {
	var level string
	if err := tx.QueryRow(ctx, `SELECT level FROM registry.admin_area WHERE id = $1`, in.LocalityID).Scan(&level); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return CreateResult{}, apperr.Invalid("unknown ward or mouza")
		}
		return CreateResult{}, err
	}
	if level != "ward" && level != "mouza" {
		return CreateResult{}, apperr.Invalid("choose a ward or mouza")
	}
	if in.Kind == "plot" && level != "mouza" {
		return CreateResult{}, apperr.Invalid("a plot must be in a mouza")
	}

	var scheme Scheme
	var pattern *string
	var scopeID uuid.UUID
	norm := NormaliseIdentifier(in.IdentifierValue)
	if in.IdentifierCode != "" {
		err := tx.QueryRow(ctx, `SELECT code, label, subject_kind, scope_level, value_pattern FROM registry.identifier_scheme WHERE code = $1`,
			in.IdentifierCode).Scan(&scheme.Code, &scheme.Label, &scheme.SubjectKind, &scheme.ScopeLevel, &pattern)
		if errors.Is(err, pgx.ErrNoRows) {
			return CreateResult{}, apperr.Invalid("unknown identifier type")
		}
		if err != nil {
			return CreateResult{}, err
		}
		if pattern != nil {
			re, err := regexp.Compile(*pattern)
			if err != nil {
				return CreateResult{}, fmt.Errorf("identifier scheme %s has a bad pattern: %w", scheme.Code, err)
			}
			if !re.MatchString(norm) {
				return CreateResult{}, apperr.Invalid("%s %q does not look valid", scheme.Label, in.IdentifierValue)
			}
		}
		if scheme.SubjectKind == "land_parcel" && in.Kind != "plot" {
			return CreateResult{}, apperr.Invalid("%s identifies land; use it with a plot", scheme.Label)
		}
		if scheme.SubjectKind == "property_unit" && in.Kind == "plot" {
			return CreateResult{}, apperr.Invalid("%s identifies a building or flat, not a plot", scheme.Label)
		}
		// The scope is the locality itself or its nearest ancestor at the
		// scheme's scope level (a KMC premises no is unique per municipality).
		err = tx.QueryRow(ctx, `
			WITH RECURSIVE up AS (
			    SELECT id, parent_id, level FROM registry.admin_area WHERE id = $1
			    UNION ALL
			    SELECT a.id, a.parent_id, a.level FROM registry.admin_area a JOIN up ON a.id = up.parent_id)
			SELECT id FROM up WHERE level = $2 LIMIT 1`, in.LocalityID, scheme.ScopeLevel).Scan(&scopeID)
		if errors.Is(err, pgx.ErrNoRows) {
			return CreateResult{}, apperr.Invalid("%s cannot be used in this locality", scheme.Label)
		}
		if err != nil {
			return CreateResult{}, err
		}

		existing, err := findByIdentifier(ctx, tx, scheme, scopeID, norm)
		if err != nil {
			return CreateResult{}, err
		}
		if existing != uuid.Nil {
			if err := link(ctx, tx, p, existing); err != nil {
				return CreateResult{}, err
			}
			return CreateResult{ID: existing, Existed: true}, nil
		}
	}

	provenance := "customer_stub"
	if p.IsPlatform() {
		provenance = "platform_curated"
	}
	unitID := ids.New()
	if _, err := tx.Exec(ctx, `
		INSERT INTO registry.property_unit (id, kind, parent_unit_id, label, address_line, locality_area_id, provenance, created_by)
		VALUES ($1, $2, $3, $4, NULLIF($5, ''), $6, $7, $8)`,
		unitID, in.Kind, in.ParentID, in.Label, in.Address, in.LocalityID, provenance, p.ActorID); err != nil {
		return CreateResult{}, err
	}
	var parcelID uuid.UUID
	if in.Kind == "plot" {
		parcelID = ids.New()
		if _, err := tx.Exec(ctx, `INSERT INTO registry.land_parcel (id, mouza_id, created_by) VALUES ($1, $2, $3)`,
			parcelID, in.LocalityID, p.ActorID); err != nil {
			return CreateResult{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO registry.unit_parcel (property_unit_id, land_parcel_id, undivided_share) VALUES ($1, $2, 1)`,
			unitID, parcelID); err != nil {
			return CreateResult{}, err
		}
	}
	if scheme.Code != "" {
		var unitArg, parcelArg *uuid.UUID
		if scheme.SubjectKind == "land_parcel" {
			parcelArg = &parcelID
		} else {
			unitArg = &unitID
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO registry.identifier (id, scheme_code, subject_kind, scope_level, land_parcel_id, property_unit_id,
			                                 scope_area_id, value_raw, value_normalised, created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			ids.New(), scheme.Code, scheme.SubjectKind, scheme.ScopeLevel, parcelArg, unitArg,
			scopeID, in.IdentifierValue, norm, p.ActorID); err != nil {
			return CreateResult{}, err
		}
	}
	if err := link(ctx, tx, p, unitID); err != nil {
		return CreateResult{}, err
	}
	return CreateResult{ID: unitID}, nil
}

func findByIdentifier(ctx context.Context, tx pgx.Tx, scheme Scheme, scopeID uuid.UUID, norm string) (uuid.UUID, error) {
	var id uuid.UUID
	var err error
	if scheme.SubjectKind == "property_unit" {
		err = tx.QueryRow(ctx, `
			SELECT property_unit_id FROM registry.identifier
			 WHERE scheme_code = $1 AND scope_area_id = $2 AND value_normalised = $3
			   AND valid_during @> CURRENT_DATE`, scheme.Code, scopeID, norm).Scan(&id)
	} else {
		// the plot unit standing on the parcel that holds the identifier
		err = tx.QueryRow(ctx, `
			SELECT u.id FROM registry.identifier i
			  JOIN registry.unit_parcel up ON up.land_parcel_id = i.land_parcel_id
			  JOIN registry.property_unit u ON u.id = up.property_unit_id AND u.kind = 'plot'
			 WHERE i.scheme_code = $1 AND i.scope_area_id = $2 AND i.value_normalised = $3
			   AND i.valid_during @> CURRENT_DATE
			 ORDER BY u.created_at LIMIT 1`, scheme.Code, scopeID, norm).Scan(&id)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	return id, err
}

func link(ctx context.Context, tx pgx.Tx, p *auth.Principal, unitID uuid.UUID) error {
	if p.IsPlatform() {
		return nil // staff curate properties; they do not keep a personal list
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO portal.account_property (organisation_id, property_unit_id, relation, added_by)
		VALUES ($1, $2, 'added', $3) ON CONFLICT DO NOTHING`, p.OrgID, unitID, p.ActorID)
	return err
}

// CanSee reports whether p may see property unitID at all.
func CanSee(ctx context.Context, q db.DBTX, p *auth.Principal, unitID uuid.UUID) (bool, error) {
	if p.Can(auth.PermPlatformReadAll) {
		var ok bool
		err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM registry.property_unit WHERE id = $1)`, unitID).Scan(&ok)
		return ok, err
	}
	var ok bool
	err := q.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM portal.account_property WHERE organisation_id = $1 AND property_unit_id = $2)`,
		p.OrgID, unitID).Scan(&ok)
	return ok, err
}

// listSelect yields one property row for organisation $1 ($2: sees all as
// staff, $3: catalog documents count). The document count follows the
// document bank's visibility rule (documents.visibleTo).
const listSelect = `
	SELECT u.id, u.kind, u.label, u.address_line, u.locality_area_id, a.name,
	       u.provenance, u.created_at,
	       (SELECT count(*) FROM registry.source_snapshot s
	         WHERE (s.property_unit_id = u.id
	                OR s.land_parcel_id IN (SELECT land_parcel_id FROM registry.unit_parcel WHERE property_unit_id = u.id))
	           AND ($2::boolean OR s.organisation_id = $1
	                OR EXISTS (SELECT 1 FROM portal.document_audience da WHERE da.snapshot_id = s.id AND da.organisation_id = $1)
	                OR ($3::boolean AND s.visibility = 'catalog')))`

func (s *Service) catalogFor(p *auth.Principal) bool { return s.catalog && s.catalogKinds[p.OrgKind] }

type listKey struct {
	At time.Time `json:"a"`
	ID uuid.UUID `json:"i"`
}

// List returns the caller's properties, most recently added first (staff:
// every property). q matches name, address or an identifier value.
func (s *Service) List(ctx context.Context, p *auth.Principal, q string, pp page.Params) (page.Page[Property], error) {
	var k listKey
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Property]{}, err
	}
	q = strings.TrimSpace(q)
	if len(q) > 100 {
		return page.Page[Property]{}, apperr.BadRequest("search text is too long")
	}
	staff := p.Can(auth.PermPlatformReadAll)
	like := "%" + escapeLike(q) + "%"
	filter := `
	   AND ($4 = '' OR u.label ILIKE $5 OR u.address_line ILIKE $5
	        OR EXISTS (SELECT 1 FROM registry.identifier i
	                    WHERE (i.property_unit_id = u.id
	                           OR i.land_parcel_id IN (SELECT land_parcel_id FROM registry.unit_parcel WHERE property_unit_id = u.id))
	                      AND (i.value_normalised = $6 OR i.value_raw ILIKE $5)))`
	var rows pgx.Rows
	if staff {
		rows, err = s.pool.Query(ctx, listSelect+`, u.created_at AS sort_at
		  FROM registry.property_unit u
		  LEFT JOIN registry.admin_area a ON a.id = u.locality_area_id
		 WHERE (NOT $7::boolean OR (u.created_at, u.id) < ($8, $9))`+filter+`
		 ORDER BY u.created_at DESC, u.id DESC LIMIT $10`,
			p.OrgID, true, s.catalogFor(p), q, like, NormaliseIdentifier(q), has, k.At, k.ID, pp.Fetch())
	} else {
		rows, err = s.pool.Query(ctx, listSelect+`, ap.created_at AS sort_at
		  FROM registry.property_unit u
		  JOIN portal.account_property ap ON ap.property_unit_id = u.id AND ap.organisation_id = $1
		  LEFT JOIN registry.admin_area a ON a.id = u.locality_area_id
		 WHERE (NOT $7::boolean OR (ap.created_at, u.id) < ($8, $9))`+filter+`
		 ORDER BY ap.created_at DESC, u.id DESC LIMIT $10`,
			p.OrgID, false, s.catalogFor(p), q, like, NormaliseIdentifier(q), has, k.At, k.ID, pp.Fetch())
	}
	if err != nil {
		return page.Page[Property]{}, err
	}
	out, err := pgx.CollectRows(rows, scanListed)
	if err != nil {
		return page.Page[Property]{}, err
	}
	pg := page.Build(out, pp, func(x Property) any { return listKey{At: x.sortAt, ID: x.ID} })
	if err := s.fillIdentifiers(ctx, pg.Items); err != nil {
		return page.Page[Property]{}, err
	}
	return pg, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// Get returns one property if the caller may see it.
func (s *Service) Get(ctx context.Context, p *auth.Principal, id uuid.UUID) (*Property, error) {
	ok, err := CanSee(ctx, s.pool, p, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.NotFound("property not found")
	}
	rows, err := s.pool.Query(ctx, listSelect+`
		  FROM registry.property_unit u
		  LEFT JOIN registry.admin_area a ON a.id = u.locality_area_id
		 WHERE u.id = $4`, p.OrgID, p.Can(auth.PermPlatformReadAll), s.catalogFor(p), id)
	if err != nil {
		return nil, err
	}
	prop, err := pgx.CollectExactlyOneRow(rows, scanProperty)
	if err != nil {
		return nil, err
	}
	one := []Property{prop}
	if err := s.fillIdentifiers(ctx, one); err != nil {
		return nil, err
	}
	prop = one[0]
	if prop.LocalityID != nil {
		label, err := localityLabel(ctx, s.pool, *prop.LocalityID)
		if err != nil {
			return nil, err
		}
		prop.LocalityPath = &label
	}
	return &prop, nil
}

func scanProperty(row pgx.CollectableRow) (Property, error) {
	var p Property
	err := row.Scan(&p.ID, &p.Kind, &p.Label, &p.Address, &p.LocalityID, &p.Locality, &p.Provenance, &p.CreatedAt, &p.DocumentCount)
	return p, err
}

func scanListed(row pgx.CollectableRow) (Property, error) {
	var p Property
	err := row.Scan(&p.ID, &p.Kind, &p.Label, &p.Address, &p.LocalityID, &p.Locality, &p.Provenance, &p.CreatedAt,
		&p.DocumentCount, &p.sortAt)
	return p, err
}

// fillIdentifiers loads identifiers for many properties in one query: the
// unit's own, its building's, and those of the land under it.
func (s *Service) fillIdentifiers(ctx context.Context, props []Property) error {
	if len(props) == 0 {
		return nil
	}
	// Strings, not uuid.UUID: in exec/simple query modes pgx has no
	// registered text encoding for a slice of a foreign uuid type.
	ids := make([]string, len(props))
	idx := map[uuid.UUID]int{}
	for i := range props {
		ids[i] = props[i].ID.String()
		idx[props[i].ID] = i
		props[i].Identifiers = []Identifier{}
	}
	rows, err := s.pool.Query(ctx, `
		WITH units AS (SELECT unnest($1::uuid[]) AS unit_id)
		SELECT un.unit_id, i.scheme_code, sc.label, i.value_raw, a.name, lower(i.valid_during),
		       CASE WHEN upper_inf(i.valid_during) THEN NULL ELSE upper(i.valid_during) END,
		       i.land_parcel_id IS NOT NULL
		  FROM units un
		  JOIN registry.identifier i
		    ON i.property_unit_id = un.unit_id
		    OR i.property_unit_id = (SELECT parent_unit_id FROM registry.property_unit WHERE id = un.unit_id)
		    OR i.land_parcel_id IN (SELECT land_parcel_id FROM registry.unit_parcel WHERE property_unit_id = un.unit_id)
		  JOIN registry.identifier_scheme sc ON sc.code = i.scheme_code
		  JOIN registry.admin_area a ON a.id = i.scope_area_id
		 ORDER BY un.unit_id, lower(i.valid_during), i.id`, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var unit uuid.UUID
		var i Identifier
		if err := rows.Scan(&unit, &i.Scheme, &i.SchemeLabel, &i.Value, &i.Scope, &i.ValidFrom, &i.ValidTo, &i.OnLand); err != nil {
			return err
		}
		n := idx[unit]
		props[n].Identifiers = append(props[n].Identifiers, i)
	}
	return rows.Err()
}

// Localities lists wards and mouzas with a readable path, ordered by it.
// q filters on the path.
func (s *Service) Localities(ctx context.Context, q string, pp page.Params) (page.Page[Locality], error) {
	var k struct {
		L  string    `json:"l"`
		ID uuid.UUID `json:"i"`
	}
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Locality]{}, err
	}
	if len(q) > 100 {
		return page.Page[Locality]{}, apperr.BadRequest("search text is too long")
	}
	rows, err := s.pool.Query(ctx, `
		WITH RECURSIVE path AS (
		    SELECT id AS leaf, id, parent_id, name, level, 0 AS depth
		      FROM registry.admin_area WHERE level IN ('ward','mouza')
		    UNION ALL
		    SELECT p.leaf, a.id, a.parent_id, a.name, a.level, p.depth + 1
		      FROM registry.admin_area a JOIN path p ON a.id = p.parent_id
		     WHERE a.level <> 'state'),
		labelled AS (
		    SELECT leaf AS id, (SELECT level FROM registry.admin_area WHERE id = leaf) AS level,
		           string_agg(name, ', ' ORDER BY depth) AS label
		      FROM path GROUP BY leaf)
		SELECT id, level, label FROM labelled
		 WHERE ($1 = '' OR label ILIKE $2)
		   AND (NOT $3::boolean OR (label, id) > ($4, $5))
		 ORDER BY label, id LIMIT $6`, strings.TrimSpace(q), "%"+escapeLike(strings.TrimSpace(q))+"%", has, k.L, k.ID, pp.Fetch())
	if err != nil {
		return page.Page[Locality]{}, err
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Locality, error) {
		var x Locality
		err := r.Scan(&x.ID, &x.Level, &x.Label)
		return x, err
	})
	if err != nil {
		return page.Page[Locality]{}, err
	}
	return page.Build(l, pp, func(x Locality) any {
		return struct {
			L  string    `json:"l"`
			ID uuid.UUID `json:"i"`
		}{x.Label, x.ID}
	}), nil
}

// Schemes lists identifier schemes by code.
func (s *Service) Schemes(ctx context.Context, pp page.Params) (page.Page[Scheme], error) {
	var after string
	if _, err := pp.Decode(&after); err != nil {
		return page.Page[Scheme]{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT code, label, subject_kind, scope_level FROM registry.identifier_scheme
	                                 WHERE code > $1 ORDER BY code LIMIT $2`, after, pp.Fetch())
	if err != nil {
		return page.Page[Scheme]{}, err
	}
	l, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Scheme])
	if err != nil {
		return page.Page[Scheme]{}, err
	}
	return page.Build(l, pp, func(x Scheme) any { return x.Code }), nil
}

func localityLabel(ctx context.Context, q db.DBTX, id uuid.UUID) (string, error) {
	var label string
	err := q.QueryRow(ctx, `
		WITH RECURSIVE up AS (
		    SELECT id, parent_id, name, level, 0 AS depth FROM registry.admin_area WHERE id = $1
		    UNION ALL
		    SELECT a.id, a.parent_id, a.name, a.level, up.depth + 1 FROM registry.admin_area a JOIN up ON a.id = up.parent_id
		     WHERE a.level <> 'state')
		SELECT string_agg(name, ', ' ORDER BY depth) FROM up`, id).Scan(&label)
	if err != nil {
		return "", fmt.Errorf("locality label: %w", err)
	}
	return label, nil
}
