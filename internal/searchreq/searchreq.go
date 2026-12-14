// Package searchreq implements "we will get it searched" (doc 05 s3.2): a
// customer asks for records that are missing, the platform sources them
// lawfully and attaches them, or reports "not found as of DATE".
package searchreq

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
)

// Service implements search requests.
type Service struct {
	pool            *pgxpool.Pool
	sla, expressSLA time.Duration
	now             func() time.Time
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool, sla, expressSLA time.Duration) *Service {
	return &Service{pool: pool, sla: sla, expressSLA: expressSLA, now: time.Now}
}

// Request is a search request.
type Request struct {
	ID             uuid.UUID  `json:"id"`
	OrganisationID uuid.UUID  `json:"organisationId"`
	Organisation   string     `json:"organisation"`
	PropertyUnitID *uuid.UUID `json:"propertyId"`
	PropertyLabel  *string    `json:"propertyLabel"`
	AddressText    *string    `json:"addressText"`
	LandDetails    *string    `json:"landDetails"`
	Priority       string     `json:"priority"`
	Status         string     `json:"status"`
	Route          *string    `json:"route"`
	DueAt          time.Time  `json:"dueAt"`
	OutcomeNote    *string    `json:"outcomeNote"`
	ClosedAt       *time.Time `json:"closedAt"`
	CreatedAt      time.Time  `json:"createdAt"`
	Documents      int        `json:"documentCount"`
	Overdue        bool       `json:"overdue"`
}

const reqSelect = `
	SELECT r.id, r.organisation_id, o.legal_name, r.property_unit_id, u.label,
	       r.address_text, r.land_details, r.priority, r.status,
	       r.route, r.due_at, r.outcome_note, r.closed_at, r.created_at,
	       (SELECT count(*) FROM portal.document_audience da WHERE da.search_request_id = r.id),
	       r.status IN ('open','sourcing') AND r.due_at < now()
	  FROM portal.search_request r
	  JOIN registry.organisation o ON o.id = r.organisation_id
	  LEFT JOIN registry.property_unit u ON u.id = r.property_unit_id`

func scan(r pgx.CollectableRow) (Request, error) {
	var q Request
	err := r.Scan(&q.ID, &q.OrganisationID, &q.Organisation, &q.PropertyUnitID, &q.PropertyLabel, &q.AddressText,
		&q.LandDetails, &q.Priority, &q.Status, &q.Route, &q.DueAt, &q.OutcomeNote, &q.ClosedAt, &q.CreatedAt, &q.Documents, &q.Overdue)
	return q, err
}

// CreateInput is a new request.
type CreateInput struct {
	PropertyUnitID *uuid.UUID `json:"propertyId"`
	AddressText    string     `json:"addressText"`
	LandDetails    string     `json:"landDetails"`
	Priority       string     `json:"priority"`
}

// Create files a request.
func (s *Service) Create(ctx context.Context, p *auth.Principal, in CreateInput) (uuid.UUID, error) {
	if err := p.Require(auth.PermSearchCreate); err != nil {
		return uuid.Nil, err
	}
	in.AddressText = strings.TrimSpace(in.AddressText)
	in.LandDetails = strings.TrimSpace(in.LandDetails)
	if in.Priority == "" {
		in.Priority = "standard"
	}
	if in.Priority != "standard" && in.Priority != "express" {
		return uuid.Nil, apperr.Invalid("priority must be standard or express")
	}
	if in.PropertyUnitID == nil && in.AddressText == "" && in.LandDetails == "" {
		return uuid.Nil, apperr.Invalid("choose a property or describe the address or land details")
	}
	if len(in.AddressText) > 1000 || len(in.LandDetails) > 2000 {
		return uuid.Nil, apperr.Invalid("description is too long")
	}
	if in.PropertyUnitID != nil {
		ok, err := property.CanSee(ctx, s.pool, p, *in.PropertyUnitID)
		if err != nil {
			return uuid.Nil, err
		}
		if !ok {
			return uuid.Nil, apperr.NotFound("property not found")
		}
	}
	sla := s.sla
	if in.Priority == "express" {
		sla = s.expressSLA // the meeting's rush fee; here it only moves the due date
	}
	id := ids.New()
	_, err := s.pool.Exec(ctx, `
		INSERT INTO portal.search_request (id, organisation_id, requested_by, property_unit_id, address_text, land_details, priority, due_at)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,''),$7,$8)`,
		id, p.OrgID, p.ActorID, in.PropertyUnitID, in.AddressText, in.LandDetails, in.Priority, s.now().Add(sla))
	return id, err
}

// Get returns a request visible to the caller.
func (s *Service) Get(ctx context.Context, p *auth.Principal, id uuid.UUID) (*Request, error) {
	rows, err := s.pool.Query(ctx, reqSelect+` WHERE r.id = $1 AND ($2::boolean OR r.organisation_id = $3)`,
		id, p.Can(auth.PermSearchWork), p.OrgID)
	if err != nil {
		return nil, err
	}
	r, err := pgx.CollectExactlyOneRow(rows, scan)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("search request not found")
	}
	return &r, err
}

type createdKey struct {
	At time.Time `json:"a"`
	ID uuid.UUID `json:"i"`
}

type dueKey struct {
	Due time.Time `json:"d"`
	ID  uuid.UUID `json:"i"`
}

// Statuses are the request statuses.
var Statuses = []string{"open", "sourcing", "fulfilled", "not_found", "cancelled"}

// ListMine lists the caller organisation's requests, newest first.
func (s *Service) ListMine(ctx context.Context, p *auth.Principal, status string, pp page.Params) (page.Page[Request], error) {
	if status != "" && !slices.Contains(Statuses, status) {
		return page.Page[Request]{}, apperr.BadRequest("unknown status")
	}
	var k createdKey
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Request]{}, err
	}
	rows, err := s.pool.Query(ctx, reqSelect+`
	 WHERE r.organisation_id = $1 AND ($2 = '' OR r.status = $2)
	   AND (NOT $3::boolean OR (r.created_at, r.id) < ($4, $5))
	 ORDER BY r.created_at DESC, r.id DESC LIMIT $6`, p.OrgID, status, has, k.At, k.ID, pp.Fetch())
	if err != nil {
		return page.Page[Request]{}, err
	}
	l, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return page.Page[Request]{}, err
	}
	return page.Build(l, pp, func(x Request) any { return createdKey{At: x.CreatedAt, ID: x.ID} }), nil
}

// Queue lists open requests for sourcers, earliest due first.
func (s *Service) Queue(ctx context.Context, p *auth.Principal, pp page.Params) (page.Page[Request], error) {
	if err := p.Require(auth.PermSearchWork); err != nil {
		return page.Page[Request]{}, err
	}
	var k dueKey
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Request]{}, err
	}
	rows, err := s.pool.Query(ctx, reqSelect+`
	 WHERE r.status IN ('open','sourcing') AND (NOT $1::boolean OR (r.due_at, r.id) > ($2, $3))
	 ORDER BY r.due_at, r.id LIMIT $4`, has, k.Due, k.ID, pp.Fetch())
	if err != nil {
		return page.Page[Request]{}, err
	}
	l, err := pgx.CollectRows(rows, scan)
	if err != nil {
		return page.Page[Request]{}, err
	}
	return page.Build(l, pp, func(x Request) any { return dueKey{Due: x.DueAt, ID: x.ID} }), nil
}

var routes = map[string]bool{"rti": true, "certified_copy": true, "customer_obtained": true, "public_portal_by_customer": true}

// StartSourcing matches the request to a property and picks a route. If the
// customer described an address that is not in their list yet, the property
// is added to their list so the results show up there.
func (s *Service) StartSourcing(ctx context.Context, p *auth.Principal, id, unitID uuid.UUID, route string) error {
	if err := p.Require(auth.PermSearchWork); err != nil {
		return err
	}
	if !routes[route] {
		return apperr.Invalid("choose a lawful route: RTI, certified copy, customer obtained, or public portal by customer")
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var org uuid.UUID
		err := tx.QueryRow(ctx, `UPDATE portal.search_request
		                            SET status = 'sourcing', property_unit_id = $2, route = $3, assigned_to = $4
		                          WHERE id = $1 AND status = 'open' RETURNING organisation_id`, id, unitID, route, p.ActorID).Scan(&org)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.Conflict("this request is not open")
		}
		if db.PgCode(err) == db.CodeForeignKey {
			return apperr.Invalid("unknown property")
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO portal.account_property (organisation_id, property_unit_id, relation, added_by)
		                        VALUES ($1,$2,'client_file',$3) ON CONFLICT DO NOTHING`, org, unitID, p.ActorID)
		return err
	})
}

// Close ends a sourcing request as fulfilled (documents attached) or
// not_found (a result, not a failure: "not found in X as of DATE").
func (s *Service) Close(ctx context.Context, p *auth.Principal, id uuid.UUID, outcome, note string, costPaise *int64) error {
	if err := p.Require(auth.PermSearchWork); err != nil {
		return err
	}
	note = strings.TrimSpace(note)
	if outcome != "fulfilled" && outcome != "not_found" {
		return apperr.Invalid("outcome must be fulfilled or not_found")
	}
	if outcome == "not_found" && note == "" {
		return apperr.Invalid("say where it was searched and as of which date")
	}
	if costPaise != nil && *costPaise < 0 {
		return apperr.Invalid("cost cannot be negative")
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var status string
		var docs int
		err := tx.QueryRow(ctx, `SELECT status, (SELECT count(*) FROM portal.document_audience WHERE search_request_id = $1)
		                           FROM portal.search_request WHERE id = $1 FOR UPDATE`, id).Scan(&status, &docs)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("search request not found")
		}
		if err != nil {
			return err
		}
		if status != "sourcing" {
			return apperr.Conflict("only a request being sourced can be closed")
		}
		if outcome == "fulfilled" && docs == 0 {
			return apperr.Invalid("attach at least one document before marking it fulfilled")
		}
		_, err = tx.Exec(ctx, `UPDATE portal.search_request SET status = $2, outcome_note = NULLIF($3, ''),
		                              sourcing_cost_paise = COALESCE($4, sourcing_cost_paise), closed_at = now()
		                        WHERE id = $1`, id, outcome, note, costPaise)
		return err
	})
}

// Cancel lets the customer cancel an open request.
func (s *Service) Cancel(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	if err := p.Require(auth.PermSearchCreate); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE portal.search_request SET status = 'cancelled', closed_at = now()
	                                WHERE id = $1 AND organisation_id = $2 AND status = 'open'`, id, p.OrgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.Conflict("only an open request can be cancelled")
	}
	return nil
}
