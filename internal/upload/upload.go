// Package upload implements chunked uploads (ADR 0009).
//
// Serverless hosts cap request bodies (Vercel: 4.5 MB) below the size of a
// scanned deed, so a file arrives as parts of at most 4 MiB. Each part is
// sealed with the blob envelope before it touches the database. Completing
// an upload reassembles the parts in order, recomputes SHA-256 (the client's
// hash is only a hint to catch corruption), sniffs the type from the bytes,
// and stores one encrypted object through blob.Store. The upload belongs to
// the actor who created it and is consumed by exactly one submission file or
// sourced document.
package upload

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/blob"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// Limits (ADR 0009).
const (
	PartSize = 4 << 20  // every part but the last is exactly this long
	MaxSize  = 25 << 20 // largest document we accept
	TTL      = 24 * time.Hour
)

// Problem codes.
const (
	CodeIncomplete   = "upload_incomplete"
	CodeSizeMismatch = "upload_size_mismatch"
	CodeHashMismatch = "upload_hash_mismatch"
	CodeTypeNotAllow = "upload_type_not_allowed"
	CodeConsumed     = "upload_consumed"
)

// Service manages uploads.
type Service struct {
	pool    *pgxpool.Pool
	sealer  *blob.Sealer
	blobs   blob.Store
	maxSize int64
	now     func() time.Time
}

// NewService builds the service. maxSize is capped at MaxSize.
func NewService(pool *pgxpool.Pool, blobs blob.Store, masterKey []byte, kid string, maxSize int64) (*Service, error) {
	s, err := blob.NewSealer(masterKey, kid)
	if err != nil {
		return nil, err
	}
	if maxSize <= 0 || maxSize > MaxSize {
		maxSize = MaxSize
	}
	return &Service{pool: pool, sealer: s, blobs: blobs, maxSize: maxSize, now: time.Now}, nil
}

// Upload is an upload as its owner sees it.
type Upload struct {
	ID            uuid.UUID `json:"id"`
	Filename      string    `json:"filename"`
	Size          int64     `json:"size"`
	PartSize      int       `json:"partSize"`
	PartCount     int       `json:"partCount"`
	Status        string    `json:"status"`
	ReceivedParts []int     `json:"receivedParts"`
	ReceivedBytes int64     `json:"receivedBytes"`
	CreatedAt     time.Time `json:"createdAt"`
	ExpiresAt     time.Time `json:"expiresAt"`
	Result        *Result   `json:"result"`
}

// Result describes the stored object of a completed upload.
type Result struct {
	SHA256    string `json:"sha256"`
	SizeBytes int64  `json:"sizeBytes"`
	MediaType string `json:"mediaType"`
}

// Part acknowledges one stored part.
type Part struct {
	PartNumber int    `json:"partNumber"`
	Size       int    `json:"size"`
	SHA256     string `json:"sha256"`
}

// CreateInput starts an upload.
type CreateInput struct {
	Filename    string  `json:"filename"`
	Size        int64   `json:"size"`
	SHA256      *string `json:"sha256"`
	ContentType *string `json:"contentType"`
}

// Create starts an upload owned by the caller.
func (s *Service) Create(ctx context.Context, p *auth.Principal, in CreateInput) (*Upload, error) {
	if err := p.Require(auth.PermUpload); err != nil {
		return nil, err
	}
	name := CleanFilename(in.Filename)
	var fields []apperr.FieldError
	if strings.TrimSpace(in.Filename) == "" {
		fields = append(fields, apperr.FieldError{Field: "filename", Message: "give the file name"})
	}
	if in.Size < 1 {
		fields = append(fields, apperr.FieldError{Field: "size", Message: "size must be the file size in bytes"})
	}
	var declared []byte
	if in.SHA256 != nil {
		b, err := hex.DecodeString(*in.SHA256)
		if err != nil || len(b) != 32 || *in.SHA256 != strings.ToLower(*in.SHA256) {
			fields = append(fields, apperr.FieldError{Field: "sha256", Message: "sha256 must be 64 lower-case hex characters"})
		}
		declared = b
	}
	hint := ""
	if in.ContentType != nil {
		hint = *in.ContentType
		if len(hint) > 100 {
			fields = append(fields, apperr.FieldError{Field: "contentType", Message: "contentType is too long"})
		}
	}
	if len(fields) > 0 {
		return nil, apperr.Fields(fields...)
	}
	if in.Size > s.maxSize {
		return nil, apperr.TooLarge("files can be at most %d MB", s.maxSize>>20)
	}
	parts := int((in.Size + PartSize - 1) / PartSize)
	id := ids.New()
	now := s.now().UTC().Truncate(time.Microsecond)
	_, err := s.pool.Exec(ctx, `
		INSERT INTO blobstore.upload (id, owner_actor_id, filename, declared_size, declared_sha256, content_type_hint,
		                              part_size, part_count, created_at, expires_at)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9,$10)`,
		id, p.ActorID, name, in.Size, declared, hint, PartSize, parts, now, now.Add(TTL))
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, p, id)
}

type row struct {
	id                    uuid.UUID
	owner                 uuid.UUID
	filename              string
	size                  int64
	declared              []byte
	partSize, partCount   int
	status                string
	objectKey, media, kid *string
	sha                   []byte
	stored                *int64
	consumedBy            *string
	createdAt, expiresAt  time.Time
}

const rowSelect = `SELECT id, owner_actor_id, filename, declared_size, declared_sha256, part_size, part_count, status,
	       object_key, media_type, encryption_key_id, content_sha256, size_bytes, consumed_by, created_at, expires_at
	  FROM blobstore.upload`

func scanRow(r pgx.Row) (row, error) {
	var u row
	err := r.Scan(&u.id, &u.owner, &u.filename, &u.size, &u.declared, &u.partSize, &u.partCount, &u.status,
		&u.objectKey, &u.media, &u.kid, &u.sha, &u.stored, &u.consumedBy, &u.createdAt, &u.expiresAt)
	return u, err
}

var errNotFound = apperr.NotFound("upload not found")

// load reads the caller's upload. Someone else's upload, or an expired one,
// is "not found". forUpdate locks it.
func (s *Service) load(ctx context.Context, q db.DBTX, owner, id uuid.UUID, lock string) (row, error) {
	u, err := scanRow(q.QueryRow(ctx, rowSelect+` WHERE id = $1 AND owner_actor_id = $2 `+lock, id, owner))
	if errors.Is(err, pgx.ErrNoRows) {
		return u, errNotFound
	}
	if err != nil {
		return u, err
	}
	if u.status != "consumed" && !s.now().Before(u.expiresAt) {
		return u, errNotFound
	}
	return u, nil
}

// Get returns the caller's upload with the parts received so far.
func (s *Service) Get(ctx context.Context, p *auth.Principal, id uuid.UUID) (*Upload, error) {
	u, err := s.load(ctx, s.pool, p.ActorID, id, "")
	if err != nil {
		return nil, err
	}
	return s.view(ctx, s.pool, u)
}

func (s *Service) view(ctx context.Context, q db.DBTX, u row) (*Upload, error) {
	out := &Upload{ID: u.id, Filename: u.filename, Size: u.size, PartSize: u.partSize, PartCount: u.partCount,
		Status: u.status, CreatedAt: u.createdAt, ExpiresAt: u.expiresAt, ReceivedParts: []int{}}
	if u.status == "pending" {
		rows, err := q.Query(ctx, `SELECT part_number, size_bytes FROM blobstore.upload_part WHERE upload_id = $1 ORDER BY part_number`, u.id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var n, sz int
			if err := rows.Scan(&n, &sz); err != nil {
				return nil, err
			}
			out.ReceivedParts = append(out.ReceivedParts, n)
			out.ReceivedBytes += int64(sz)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
	} else {
		out.ReceivedBytes = u.size
		for i := 1; i <= u.partCount; i++ {
			out.ReceivedParts = append(out.ReceivedParts, i)
		}
		out.Result = &Result{SHA256: hex.EncodeToString(u.sha), SizeBytes: deref(u.stored), MediaType: deref(u.media)}
	}
	return out, nil
}

func deref[T any](p *T) T {
	var z T
	if p == nil {
		return z
	}
	return *p
}

func expectedPartSize(u row, n int) int {
	if n < u.partCount {
		return u.partSize
	}
	return int(u.size - int64(u.partCount-1)*int64(u.partSize))
}

// PutPart stores part n (1-based). Repeating a part replaces it.
func (s *Service) PutPart(ctx context.Context, p *auth.Principal, id uuid.UUID, n int, body io.Reader) (*Part, error) {
	if err := p.Require(auth.PermUpload); err != nil {
		return nil, err
	}
	// Read before touching the database so no lock waits on a slow client.
	data, err := io.ReadAll(io.LimitReader(body, PartSize+1))
	if err != nil {
		return nil, apperr.BadRequest("could not read the part body")
	}
	if len(data) > PartSize {
		return nil, apperr.TooLarge("a part can be at most %d bytes", PartSize)
	}
	var out Part
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		// FOR SHARE: parts may arrive in parallel, but not while completing.
		u, err := s.load(ctx, tx, p.ActorID, id, "FOR SHARE")
		if err != nil {
			return err
		}
		if u.status != "pending" {
			return apperr.Conflict("this upload is already complete")
		}
		if n < 1 || n > u.partCount {
			return apperr.Invalid("part number must be between 1 and %d", u.partCount).WithCode(CodeSizeMismatch)
		}
		if want := expectedPartSize(u, n); len(data) != want {
			return apperr.Invalid("part %d must be exactly %d bytes, got %d", n, want, len(data)).WithCode(CodeSizeMismatch)
		}
		sum := sha256.Sum256(data)
		sealed, err := s.sealer.Seal(partBinding(id, n), data)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO blobstore.upload_part (upload_id, part_number, size_bytes, sha256, sealed)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (upload_id, part_number) DO UPDATE
			   SET size_bytes = EXCLUDED.size_bytes, sha256 = EXCLUDED.sha256, sealed = EXCLUDED.sealed, created_at = now()`,
			id, n, len(data), sum[:], sealed)
		out = Part{PartNumber: n, Size: len(data), SHA256: hex.EncodeToString(sum[:])}
		return err
	})
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func partBinding(id uuid.UUID, n int) string { return fmt.Sprintf("upload/%s/%d", id, n) }

// ObjectKey is where a completed upload's object is stored.
func ObjectKey(id uuid.UUID) string { return "upl/" + id.String() }

// Complete assembles and stores the upload. Completing again returns the
// stored result.
func (s *Service) Complete(ctx context.Context, p *auth.Principal, id uuid.UUID) (*Upload, error) {
	if err := p.Require(auth.PermUpload); err != nil {
		return nil, err
	}
	var out *Upload
	var storedKey string
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		storedKey = ""
		u, err := s.load(ctx, tx, p.ActorID, id, "FOR UPDATE")
		if err != nil {
			return err
		}
		if u.status != "pending" {
			out, err = s.view(ctx, tx, u)
			return err
		}
		var have int
		var bytesIn int64
		if err := tx.QueryRow(ctx, `SELECT count(*), COALESCE(sum(size_bytes), 0) FROM blobstore.upload_part WHERE upload_id = $1`, id).
			Scan(&have, &bytesIn); err != nil {
			return err
		}
		if have != u.partCount {
			return apperr.Conflict("%d of %d parts have arrived", have, u.partCount).WithCode(CodeIncomplete)
		}
		if bytesIn != u.size {
			return apperr.Invalid("received %d bytes, expected %d", bytesIn, u.size).WithCode(CodeSizeMismatch)
		}
		key := ObjectKey(id)
		// A previous attempt may have stored the object and then failed to
		// commit; replace it rather than fail on the existing key.
		if err := s.blobs.Delete(ctx, key); err != nil {
			return err
		}
		stored, err := s.blobs.Put(ctx, key, &partReader{ctx: ctx, q: tx, s: s, id: id, count: u.partCount}, s.maxSize)
		if err != nil {
			return err // includes upload_type_not_allowed from the sniffer
		}
		storedKey = key
		if u.declared != nil && !bytes.Equal(u.declared, stored.SHA256[:]) {
			return apperr.Invalid("the file's SHA-256 does not match the one given when the upload started; send the parts again").
				WithCode(CodeHashMismatch)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE blobstore.upload
			   SET status = 'completed', object_key = $2, content_sha256 = $3, size_bytes = $4, media_type = $5,
			       encryption_key_id = $6, completed_at = now()
			 WHERE id = $1`, id, stored.Key, stored.SHA256[:], stored.Size, stored.MediaType, stored.EncryptionKID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM blobstore.upload_part WHERE upload_id = $1`, id); err != nil {
			return err
		}
		u.status, u.objectKey, u.sha, u.stored, u.media, u.kid = "completed", &stored.Key, stored.SHA256[:], &stored.Size, &stored.MediaType, &stored.EncryptionKID
		out, err = s.view(ctx, tx, u)
		return err
	})
	if err != nil {
		if storedKey != "" {
			// The row did not commit; the object must not outlive it. The
			// orphan sweeper is the backstop if this delete fails too.
			_ = s.blobs.Delete(context.WithoutCancel(ctx), storedKey)
		}
		return nil, err
	}
	return out, nil
}

// partReader streams decrypted parts in order, checking each part's hash.
type partReader struct {
	ctx   context.Context
	q     db.DBTX
	s     *Service
	id    uuid.UUID
	count int
	next  int
	buf   []byte
}

func (r *partReader) Read(p []byte) (int, error) {
	for len(r.buf) == 0 {
		if r.next >= r.count {
			return 0, io.EOF
		}
		r.next++
		var sealed, sum []byte
		if err := r.q.QueryRow(r.ctx, `SELECT sealed, sha256 FROM blobstore.upload_part WHERE upload_id = $1 AND part_number = $2`,
			r.id, r.next).Scan(&sealed, &sum); err != nil {
			return 0, fmt.Errorf("read part %d: %w", r.next, err)
		}
		plain, err := r.s.sealer.Open(partBinding(r.id, r.next), sealed)
		if err != nil {
			return 0, fmt.Errorf("open part %d: %w", r.next, err)
		}
		if got := sha256.Sum256(plain); !bytes.Equal(got[:], sum) {
			return 0, fmt.Errorf("part %d does not match its recorded hash", r.next)
		}
		r.buf = plain
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

// Abort deletes an upload that has not been used.
func (s *Service) Abort(ctx context.Context, p *auth.Principal, id uuid.UUID) error {
	var key *string
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		u, err := s.load(ctx, tx, p.ActorID, id, "FOR UPDATE")
		if err != nil {
			return err
		}
		if u.status == "consumed" {
			return apperr.Conflict("this upload is already attached and cannot be aborted").WithCode(CodeConsumed)
		}
		key = u.objectKey
		_, err = tx.Exec(ctx, `DELETE FROM blobstore.upload WHERE id = $1`, id)
		return err
	})
	if err == nil && key != nil {
		_ = s.blobs.Delete(context.WithoutCancel(ctx), *key)
	}
	return err
}

// Taken is a completed upload handed to a consumer.
type Taken struct {
	Stored   blob.Stored
	Filename string
	// Again is true when this consumer already took the upload earlier (a
	// retried request); the caller should return its existing resource.
	Again bool
}

// Consume marks the caller's completed upload as used by consumer (e.g.
// "submission:<id>"), inside the caller's transaction. It is idempotent for
// the same consumer and refuses any other.
func Consume(ctx context.Context, tx pgx.Tx, owner, id uuid.UUID, consumer string, now time.Time) (Taken, error) {
	u, err := scanRow(tx.QueryRow(ctx, rowSelect+` WHERE id = $1 AND owner_actor_id = $2 FOR UPDATE`, id, owner))
	if errors.Is(err, pgx.ErrNoRows) {
		return Taken{}, apperr.NotFound("upload not found")
	}
	if err != nil {
		return Taken{}, err
	}
	switch u.status {
	case "pending":
		if !now.Before(u.expiresAt) {
			return Taken{}, apperr.NotFound("upload not found")
		}
		return Taken{}, apperr.Conflict("complete the upload first").WithCode(CodeIncomplete)
	case "consumed":
		if deref(u.consumedBy) != consumer {
			return Taken{}, apperr.Conflict("this upload is already attached elsewhere").WithCode(CodeConsumed)
		}
	default:
		if !now.Before(u.expiresAt) {
			return Taken{}, apperr.NotFound("upload not found")
		}
		if _, err := tx.Exec(ctx, `UPDATE blobstore.upload SET status = 'consumed', consumed_by = $2 WHERE id = $1`, id, consumer); err != nil {
			return Taken{}, err
		}
	}
	var sha [32]byte
	copy(sha[:], u.sha)
	return Taken{
		Stored:   blob.Stored{Key: deref(u.objectKey), SHA256: sha, Size: deref(u.stored), EncryptionKID: deref(u.kid), MediaType: deref(u.media)},
		Filename: u.filename,
		Again:    u.status == "consumed",
	}, nil
}

// Sweep deletes uploads past their expiry that were never consumed, with
// their parts and stored objects.
func (s *Service) Sweep(ctx context.Context) (int, error) {
	rows, err := s.pool.Query(ctx, `DELETE FROM blobstore.upload WHERE status <> 'consumed' AND expires_at < $1 RETURNING object_key`, s.now())
	if err != nil {
		return 0, err
	}
	keys, err := pgx.CollectRows(rows, pgx.RowTo[*string])
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, k := range keys {
		if k != nil {
			if err := s.blobs.Delete(ctx, *k); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return len(keys), errors.Join(errs...)
}

// CleanFilename keeps the base name, drops control characters and quotes,
// and bounds the length, so it is safe in a Content-Disposition header.
func CleanFilename(n string) string {
	n = strings.TrimSpace(strings.ReplaceAll(n, `\`, "/"))
	n = path.Base(n)
	n = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == utf8.RuneError {
			return -1
		}
		return r
	}, n)
	if n == "" || n == "." || n == "/" {
		n = "upload"
	}
	for len(n) > 255 {
		r := []rune(n)
		n = string(r[:len(r)-1])
	}
	return n
}
