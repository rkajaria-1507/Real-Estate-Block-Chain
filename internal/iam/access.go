package iam

import (
	"context"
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

// AccessRequestInput is the public "request access" form.
type AccessRequestInput struct {
	Name         string  `json:"name"`
	Email        string  `json:"email"`
	Organisation string  `json:"organisation"`
	Segment      string  `json:"segment"`
	Message      *string `json:"message"`
	Website      *string `json:"website"` // honeypot
}

// AccessRequest is a stored request.
type AccessRequest struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	Email        string     `json:"email"`
	Organisation string     `json:"organisation"`
	Segment      string     `json:"segment"`
	Message      *string    `json:"message"`
	Status       string     `json:"status"`
	Note         *string    `json:"note"`
	CreatedAt    time.Time  `json:"createdAt"`
	TriagedAt    *time.Time `json:"triagedAt"`
	TriagedBy    *string    `json:"triagedBy"`
}

var (
	segments        = []string{"law_firm", "lender", "broker", "developer", "government", "individual", "other"}
	requestStatuses = []string{"new", "contacted", "invited", "declined", "spam"}
)

func checkLen(fields *[]apperr.FieldError, field, v string, maxRunes int, required bool, msg string) {
	n := utf8.RuneCountInString(v)
	if (required && n == 0) || n > maxRunes {
		*fields = append(*fields, apperr.FieldError{Field: field, Message: msg})
	}
}

// CreateAccessRequest stores a request from the public site. A filled
// honeypot is accepted and dropped, so bots learn nothing.
func (s *Service) CreateAccessRequest(ctx context.Context, in AccessRequestInput) error {
	if in.Website != nil && strings.TrimSpace(*in.Website) != "" {
		return nil
	}
	in.Name, in.Organisation = strings.TrimSpace(in.Name), strings.TrimSpace(in.Organisation)
	in.Email = NormaliseEmail(in.Email)
	msg := ""
	if in.Message != nil {
		msg = strings.TrimSpace(*in.Message)
	}
	var fields []apperr.FieldError
	checkLen(&fields, "name", in.Name, 200, true, "give your name (max 200 characters)")
	checkLen(&fields, "organisation", in.Organisation, 200, true, "give your organisation (max 200 characters)")
	checkLen(&fields, "message", msg, 2000, false, "message is too long (max 2000 characters)")
	if a, err := mail.ParseAddress(in.Email); err != nil || a.Address != in.Email || len(in.Email) > 254 {
		fields = append(fields, apperr.FieldError{Field: "email", Message: "enter a valid work email"})
	}
	if !slices.Contains(segments, in.Segment) {
		fields = append(fields, apperr.FieldError{Field: "segment", Message: "choose what best describes you"})
	}
	if len(fields) > 0 {
		return apperr.Fields(fields...)
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO pii.access_request (id, name, email, organisation, segment, message)
	                             VALUES ($1,$2,$3,$4,$5,NULLIF($6,''))`, ids.New(), in.Name, in.Email, in.Organisation, in.Segment, msg)
	return err
}

const requestSelect = `SELECT r.id, r.name, r.email, r.organisation, r.segment, r.message, r.status, r.note,
	       r.created_at, r.triaged_at, pt.display_name
	  FROM pii.access_request r
	  LEFT JOIN registry.actor a ON a.id = r.triaged_by
	  LEFT JOIN pii.party pt ON pt.id = a.party_id`

func scanRequest(r pgx.Row) (AccessRequest, error) {
	var x AccessRequest
	err := r.Scan(&x.ID, &x.Name, &x.Email, &x.Organisation, &x.Segment, &x.Message, &x.Status, &x.Note,
		&x.CreatedAt, &x.TriagedAt, &x.TriagedBy)
	return x, err
}

// ListAccessRequests lists requests newest first (platform admins).
func (s *Service) ListAccessRequests(ctx context.Context, p *auth.Principal, status string, pp page.Params) (page.Page[AccessRequest], error) {
	if err := p.Require(auth.PermAccessRequests); err != nil {
		return page.Page[AccessRequest]{}, err
	}
	if status != "" && !slices.Contains(requestStatuses, status) {
		return page.Page[AccessRequest]{}, apperr.BadRequest("unknown status")
	}
	var k createdKey
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[AccessRequest]{}, err
	}
	rows, err := s.pool.Query(ctx, requestSelect+`
	 WHERE ($1 = '' OR r.status = $1) AND (NOT $2::boolean OR (r.created_at, r.id) < ($3, $4))
	 ORDER BY r.created_at DESC, r.id DESC LIMIT $5`, status, has, k.At, k.ID, pp.Fetch())
	if err != nil {
		return page.Page[AccessRequest]{}, err
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (AccessRequest, error) { return scanRequest(r) })
	if err != nil {
		return page.Page[AccessRequest]{}, err
	}
	return page.Build(l, pp, func(x AccessRequest) any { return createdKey{At: x.CreatedAt, ID: x.ID} }), nil
}

// GetAccessRequest returns one request (platform admins).
func (s *Service) GetAccessRequest(ctx context.Context, p *auth.Principal, id uuid.UUID) (*AccessRequest, error) {
	if err := p.Require(auth.PermAccessRequests); err != nil {
		return nil, err
	}
	x, err := scanRequest(s.pool.QueryRow(ctx, requestSelect+` WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("access request not found")
	}
	if err != nil {
		return nil, err
	}
	return &x, nil
}

// TriageAccessRequest records what was done with a request.
func (s *Service) TriageAccessRequest(ctx context.Context, p *auth.Principal, id uuid.UUID, status string, note *string) (*AccessRequest, error) {
	if err := p.Require(auth.PermAccessRequests); err != nil {
		return nil, err
	}
	if status == "new" || !slices.Contains(requestStatuses, status) {
		return nil, apperr.Fields(apperr.FieldError{Field: "status", Message: "choose contacted, invited, declined or spam"})
	}
	n := ""
	if note != nil {
		n = strings.TrimSpace(*note)
	}
	if utf8.RuneCountInString(n) > 2000 {
		return nil, apperr.Fields(apperr.FieldError{Field: "note", Message: "note is too long (max 2000 characters)"})
	}
	var out AccessRequest
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE pii.access_request SET status = $2, note = COALESCE(NULLIF($3, ''), note),
		                                 triaged_at = now(), triaged_by = $4 WHERE id = $1`, id, status, n, p.ActorID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.NotFound("access request not found")
		}
		if err := audit(ctx, tx, &p.ActorID, "access_request.triage", nil, "access_request", &id, map[string]any{"status": status}); err != nil {
			return err
		}
		out, err = scanRequest(tx.QueryRow(ctx, requestSelect+` WHERE r.id = $1`, id))
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// PurgeAccessRequests deletes requests triaged as declined or spam more
// than 90 days ago (data minimisation; doc 04).
func (s *Service) PurgeAccessRequests(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `DELETE FROM pii.access_request
	                                WHERE status IN ('declined','spam') AND triaged_at < now() - interval '90 days'`)
	return tag.RowsAffected(), err
}
