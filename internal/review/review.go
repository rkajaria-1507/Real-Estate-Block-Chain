// Package review implements the owner-submission review queue (doc 05 s3.1).
//
// Files a customer uploads are NOT evidence. They sit on a submission until a
// platform reviewer accepts it; only then does each file become an immutable
// source snapshot (source_system = customer_document, visibility = private,
// held by the submitting organisation). Accepting never makes the uploader
// the owner of anything.
package review

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
)

// Service implements submissions and the reviewer queue.
type Service struct {
	pool *pgxpool.Pool
	docs *documents.Service
	sla  time.Duration
	now  func() time.Time
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool, docs *documents.Service, sla time.Duration) *Service {
	return &Service{pool: pool, docs: docs, sla: sla, now: time.Now}
}

// Submission is a customer's upload bundle.
type Submission struct {
	ID             uuid.UUID  `json:"id"`
	OrganisationID uuid.UUID  `json:"organisationId"`
	Organisation   string     `json:"organisation"`
	PropertyUnitID uuid.UUID  `json:"propertyId"`
	PropertyLabel  string     `json:"propertyLabel"`
	Status         string     `json:"status"`
	CustomerNote   string     `json:"customerNote,omitempty"`
	SubmittedAt    *time.Time `json:"submittedAt,omitempty"`
	DueAt          *time.Time `json:"dueAt,omitempty"`
	ReviewerID     *uuid.UUID `json:"reviewerId,omitempty"`
	DecidedAt      *time.Time `json:"decidedAt,omitempty"`
	DecisionReason string     `json:"decisionReason,omitempty"`
	CreatedAt      time.Time  `json:"createdAt"`
	Files          []File     `json:"files"`
}

// Overdue reports whether review has passed its due date.
func (s Submission) Overdue(now time.Time) bool {
	return s.DueAt != nil && (s.Status == "submitted" || s.Status == "in_review") && now.After(*s.DueAt)
}

// File is one uploaded file.
type File struct {
	ID         uuid.UUID  `json:"id"`
	Filename   string     `json:"filename"`
	MediaType  string     `json:"mediaType"`
	SizeBytes  int64      `json:"sizeBytes"`
	SHA256     string     `json:"sha256"`
	SnapshotID *uuid.UUID `json:"documentId,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
}

const subSelect = `
	SELECT s.id, s.organisation_id, o.legal_name, s.property_unit_id, u.label, s.status,
	       COALESCE(s.customer_note, ''), s.submitted_at, s.due_at, s.reviewer_id, s.decided_at,
	       COALESCE(s.decision_reason, ''), s.created_at
	  FROM portal.submission s
	  JOIN registry.organisation o ON o.id = s.organisation_id
	  JOIN registry.property_unit u ON u.id = s.property_unit_id`

func scanSub(r pgx.CollectableRow) (Submission, error) {
	var s Submission
	err := r.Scan(&s.ID, &s.OrganisationID, &s.Organisation, &s.PropertyUnitID, &s.PropertyLabel, &s.Status,
		&s.CustomerNote, &s.SubmittedAt, &s.DueAt, &s.ReviewerID, &s.DecidedAt, &s.DecisionReason, &s.CreatedAt)
	return s, err
}

// Create starts a draft submission for a property in the caller's list.
func (s *Service) Create(ctx context.Context, p *auth.Principal, unitID uuid.UUID, note string) (uuid.UUID, error) {
	if err := p.Require(auth.PermSubmissionCreate); err != nil {
		return uuid.Nil, err
	}
	note = strings.TrimSpace(note)
	if len(note) > 2000 {
		return uuid.Nil, apperr.Invalid("note is too long (max 2000 characters)")
	}
	ok, err := property.CanSee(ctx, s.pool, p, unitID)
	if err != nil {
		return uuid.Nil, err
	}
	if !ok {
		return uuid.Nil, apperr.NotFound("property not found")
	}
	id := ids.New()
	_, err = s.pool.Exec(ctx, `
		INSERT INTO portal.submission (id, organisation_id, property_unit_id, created_by, customer_note)
		VALUES ($1,$2,$3,$4,NULLIF($5,''))`, id, p.OrgID, unitID, p.ActorID, note)
	return id, err
}

// Get returns a submission visible to the caller: its own organisation's, or
// any for reviewers.
func (s *Service) Get(ctx context.Context, p *auth.Principal, id uuid.UUID) (*Submission, error) {
	staff := p.Can(auth.PermReviewWork)
	rows, err := s.pool.Query(ctx, subSelect+` WHERE s.id = $1 AND ($2::boolean OR s.organisation_id = $3)`, id, staff, p.OrgID)
	if err != nil {
		return nil, err
	}
	sub, err := pgx.CollectExactlyOneRow(rows, scanSub)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("submission not found")
	}
	if err != nil {
		return nil, err
	}
	sub.Files, err = s.files(ctx, s.pool, id)
	return &sub, err
}

func (s *Service) files(ctx context.Context, q db.DBTX, subID uuid.UUID) ([]File, error) {
	rows, err := q.Query(ctx, `SELECT id, original_filename, media_type, size_bytes, encode(content_sha256, 'hex'), snapshot_id, created_at
	                             FROM portal.submission_file WHERE submission_id = $1 ORDER BY created_at`, subID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[File])
}

// ListMine lists the caller organisation's submissions.
func (s *Service) ListMine(ctx context.Context, p *auth.Principal) ([]Submission, error) {
	rows, err := s.pool.Query(ctx, subSelect+` WHERE s.organisation_id = $1 ORDER BY s.created_at DESC LIMIT 200`, p.OrgID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSub)
}

// AddFile uploads one file to a draft (or needs-info) submission.
func (s *Service) AddFile(ctx context.Context, p *auth.Principal, subID uuid.UUID, filename string, body io.Reader) (uuid.UUID, error) {
	if err := p.Require(auth.PermSubmissionCreate); err != nil {
		return uuid.Nil, err
	}
	filename = cleanFilename(filename)
	sub, err := s.Get(ctx, p, subID)
	if err != nil {
		return uuid.Nil, err
	}
	if sub.OrganisationID != p.OrgID {
		return uuid.Nil, apperr.NotFound("submission not found")
	}
	if sub.Status != "draft" && sub.Status != "needs_info" {
		return uuid.Nil, apperr.Conflict("files can only be added before submitting or when the team asks for more information")
	}
	if len(sub.Files) >= 20 {
		return uuid.Nil, apperr.Invalid("a submission can hold at most 20 files")
	}
	fileID := ids.New()
	stored, err := s.docs.PutUpload(ctx, "upl/"+fileID.String(), body)
	if err != nil {
		return uuid.Nil, err
	}
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		// re-check status under lock: the submission may have been submitted
		// in another tab between our read and now
		var status string
		if err := tx.QueryRow(ctx, `SELECT status FROM portal.submission WHERE id = $1 AND organisation_id = $2 FOR UPDATE`,
			subID, p.OrgID).Scan(&status); err != nil {
			return err
		}
		if status != "draft" && status != "needs_info" {
			return apperr.Conflict("this submission can no longer take files")
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO portal.submission_file (id, submission_id, uploaded_by, object_key, encryption_key_id,
			                                    content_sha256, size_bytes, media_type, original_filename)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)`,
			fileID, subID, p.ActorID, stored.Key, stored.EncryptionKID, stored.SHA256[:], stored.Size, stored.MediaType, filename)
		if db.ConstraintName(err) == "submission_file_content_uq" {
			return apperr.Conflict("this file is already attached to the submission")
		}
		return err
	})
	if err != nil {
		_ = s.docs.DeleteObject(context.WithoutCancel(ctx), stored.Key)
		return uuid.Nil, err
	}
	return fileID, nil
}

// Submit sends a draft or needs-info submission to the review queue.
func (s *Service) Submit(ctx context.Context, p *auth.Principal, subID uuid.UUID, note string) error {
	if err := p.Require(auth.PermSubmissionCreate); err != nil {
		return err
	}
	note = strings.TrimSpace(note)
	if len(note) > 2000 {
		return apperr.Invalid("note is too long (max 2000 characters)")
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var status string
		var nFiles int
		err := tx.QueryRow(ctx, `
			SELECT s.status, (SELECT count(*) FROM portal.submission_file f WHERE f.submission_id = s.id)
			  FROM portal.submission s WHERE s.id = $1 AND s.organisation_id = $2 FOR UPDATE`, subID, p.OrgID).Scan(&status, &nFiles)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("submission not found")
		}
		if err != nil {
			return err
		}
		if status != "draft" && status != "needs_info" {
			return apperr.Conflict("this submission was already sent")
		}
		if nFiles == 0 {
			return apperr.Invalid("add at least one file before submitting")
		}
		now := s.now()
		// A resubmission after needs_info keeps the original due date: the
		// SLA promise does not reset because we asked a question.
		_, err = tx.Exec(ctx, `
			UPDATE portal.submission
			   SET status = 'submitted',
			       customer_note = COALESCE(NULLIF($2, ''), customer_note),
			       submitted_at = COALESCE(submitted_at, $3),
			       due_at = COALESCE(due_at, $4)
			 WHERE id = $1`, subID, note, now, now.Add(s.sla))
		return err
	})
}

// Withdraw lets the customer pull a submission before a decision.
func (s *Service) Withdraw(ctx context.Context, p *auth.Principal, subID uuid.UUID) error {
	if err := p.Require(auth.PermSubmissionCreate); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE portal.submission SET status = 'withdrawn'
	                                WHERE id = $1 AND organisation_id = $2 AND status IN ('draft','submitted','needs_info')`, subID, p.OrgID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.Conflict("this submission can no longer be withdrawn")
	}
	return nil
}

// Queue lists open review work, overdue first.
func (s *Service) Queue(ctx context.Context, p *auth.Principal) ([]Submission, error) {
	if err := p.Require(auth.PermReviewWork); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, subSelect+` WHERE s.status IN ('submitted','in_review','needs_info')
	                                            ORDER BY s.status = 'needs_info', s.due_at NULLS LAST LIMIT 200`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSub)
}

// Claim assigns a specific submitted item to the reviewer. The conditional
// UPDATE is the lock: of two reviewers clicking at once, exactly one wins.
func (s *Service) Claim(ctx context.Context, p *auth.Principal, subID uuid.UUID) error {
	if err := p.Require(auth.PermReviewWork); err != nil {
		return err
	}
	tag, err := s.pool.Exec(ctx, `UPDATE portal.submission SET status = 'in_review', reviewer_id = $2, claimed_at = now()
	                                WHERE id = $1 AND status = 'submitted'`, subID, p.ActorID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.Conflict("this submission is not waiting for review (someone may have claimed it)")
	}
	return nil
}

// ClaimNext claims the most urgent unclaimed submission. SKIP LOCKED lets
// several reviewers pull from the queue at once without blocking each other.
func (s *Service) ClaimNext(ctx context.Context, p *auth.Principal) (uuid.UUID, error) {
	if err := p.Require(auth.PermReviewWork); err != nil {
		return uuid.Nil, err
	}
	var id uuid.UUID
	err := s.pool.QueryRow(ctx, `
		UPDATE portal.submission SET status = 'in_review', reviewer_id = $1, claimed_at = now()
		 WHERE id = (SELECT id FROM portal.submission WHERE status = 'submitted'
		              ORDER BY due_at LIMIT 1 FOR UPDATE SKIP LOCKED)
		RETURNING id`, p.ActorID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, apperr.NotFound("the queue is empty")
	}
	return id, err
}

// Release puts a claimed item back in the queue.
func (s *Service) Release(ctx context.Context, p *auth.Principal, subID uuid.UUID) error {
	return s.decideSimple(ctx, p, subID, "submitted", "")
}

// FileMeta is what the reviewer records about each file on acceptance.
type FileMeta struct {
	FileID          uuid.UUID
	Title           string
	SourceRecordRef string
	RecordAsOf      time.Time
}

// Decision is a reviewer's decision.
type Decision struct {
	Outcome string // "accept" | "reject" | "needs_info"
	Reason  string
	Files   []FileMeta // required for accept, one per file
}

// Decide records the reviewer's decision on a claimed submission.
func (s *Service) Decide(ctx context.Context, p *auth.Principal, subID uuid.UUID, d Decision) error {
	if err := p.Require(auth.PermReviewWork); err != nil {
		return err
	}
	d.Reason = strings.TrimSpace(d.Reason)
	switch d.Outcome {
	case "reject":
		if d.Reason == "" {
			return apperr.Invalid("give a reason for rejecting")
		}
		return s.decideSimple(ctx, p, subID, "rejected", d.Reason)
	case "needs_info":
		if d.Reason == "" {
			return apperr.Invalid("say what information is needed")
		}
		return s.decideSimple(ctx, p, subID, "needs_info", d.Reason)
	case "accept":
		return s.accept(ctx, p, subID, d)
	default:
		return apperr.Invalid("decision must be accept, reject or needs_info")
	}
}

func (s *Service) decideSimple(ctx context.Context, p *auth.Principal, subID uuid.UUID, to, reason string) error {
	if err := p.Require(auth.PermReviewWork); err != nil {
		return err
	}
	decided := to == "rejected"
	tag, err := s.pool.Exec(ctx, `
		UPDATE portal.submission
		   SET status = $3, decision_reason = NULLIF($4, ''),
		       decided_at = CASE WHEN $5 THEN now() ELSE NULL END,
		       reviewer_id = CASE WHEN $3 = 'submitted' THEN NULL ELSE reviewer_id END,
		       claimed_at  = CASE WHEN $3 = 'submitted' THEN NULL ELSE claimed_at END
		 WHERE id = $1 AND status = 'in_review' AND (reviewer_id = $2 OR $6)`,
		subID, p.ActorID, to, reason, decided, p.Role == auth.RolePlatformAdmin)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.Conflict("claim this submission before deciding on it")
	}
	return nil
}

func (s *Service) accept(ctx context.Context, p *auth.Principal, subID uuid.UUID, d Decision) error {
	meta := map[uuid.UUID]FileMeta{}
	for _, f := range d.Files {
		f.Title = strings.TrimSpace(f.Title)
		if f.Title == "" || len(f.Title) > 200 {
			return apperr.Invalid("every file needs a title (max 200 characters)")
		}
		if f.RecordAsOf.IsZero() {
			return apperr.Invalid("every file needs the date the record is as of")
		}
		meta[f.FileID] = f
	}
	return db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var org, unit, reviewer uuid.UUID
		var status string
		err := tx.QueryRow(ctx, `SELECT organisation_id, property_unit_id, status, COALESCE(reviewer_id, '00000000-0000-0000-0000-000000000000')
		                           FROM portal.submission WHERE id = $1 FOR UPDATE`, subID).Scan(&org, &unit, &status, &reviewer)
		if errors.Is(err, pgx.ErrNoRows) {
			return apperr.NotFound("submission not found")
		}
		if err != nil {
			return err
		}
		if status != "in_review" || (reviewer != p.ActorID && p.Role != auth.RolePlatformAdmin) {
			return apperr.Conflict("claim this submission before deciding on it")
		}
		rows, err := tx.Query(ctx, `SELECT id, object_key, encryption_key_id, content_sha256, size_bytes, media_type, uploaded_by, created_at
		                              FROM portal.submission_file WHERE submission_id = $1 ORDER BY created_at`, subID)
		if err != nil {
			return err
		}
		type fileRow struct {
			id       uuid.UUID
			key, kid string
			sha      []byte
			size     int64
			media    string
			uploader uuid.UUID
			at       time.Time
		}
		files, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (fileRow, error) {
			var f fileRow
			err := r.Scan(&f.id, &f.key, &f.kid, &f.sha, &f.size, &f.media, &f.uploader, &f.at)
			return f, err
		})
		if err != nil {
			return err
		}
		if len(files) == 0 {
			return apperr.Invalid("there are no files to accept")
		}
		var pending []documents.PendingLedger
		for _, f := range files {
			m, ok := meta[f.id]
			if !ok {
				return apperr.Invalid("describe every file before accepting")
			}
			snapID := ids.New()
			var sha [32]byte
			copy(sha[:], f.sha)
			pl, err := documents.Ingest(ctx, tx, documents.IngestInput{
				ID: snapID, SourceSystem: "customer_document", OrganisationID: org,
				PropertyUnitID: &unit, Title: m.Title,
				// retrieved_by/at describe who obtained the record: the
				// uploader, when they uploaded it, not the reviewer.
				RetrievedBy: f.uploader, RetrievedAt: f.at, RetrievalMethod: "customer_upload",
				SourceRecordRef: m.SourceRecordRef, RecordAsOf: m.RecordAsOf,
				Object:     blobStored(f.key, sha, f.size, f.kid, f.media),
				LegalBasis: "customer_consent", Visibility: "private",
			})
			if err != nil {
				return err
			}
			pending = append(pending, pl)
			if _, err := tx.Exec(ctx, `UPDATE portal.submission_file SET snapshot_id = $2 WHERE id = $1`, f.id, snapID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE portal.submission SET status = 'accepted', decided_at = now(), decision_reason = NULLIF($2, '')
		                            WHERE id = $1`, subID, d.Reason); err != nil {
			return err
		}
		return documents.Flush(ctx, tx, pending)
	})
}

// FileContent returns an uploaded file's bytes to its own organisation or a
// reviewer.
func (s *Service) FileContent(ctx context.Context, p *auth.Principal, subID, fileID uuid.UUID) ([]byte, string, error) {
	sub, err := s.Get(ctx, p, subID)
	if err != nil {
		return nil, "", err
	}
	var key, media string
	err = s.pool.QueryRow(ctx, `SELECT object_key, media_type FROM portal.submission_file WHERE id = $1 AND submission_id = $2`,
		fileID, sub.ID).Scan(&key, &media)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", apperr.NotFound("file not found")
	}
	if err != nil {
		return nil, "", err
	}
	b, err := s.docs.ReadObject(ctx, key)
	return b, media, err
}

func cleanFilename(n string) string {
	n = strings.TrimSpace(n)
	if i := strings.LastIndexAny(n, `/\`); i >= 0 {
		n = n[i+1:]
	}
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' {
			return -1
		}
		return r
	}, n)
	if n == "" {
		n = "upload"
	}
	if len(n) > 255 {
		n = n[:255]
	}
	return n
}
