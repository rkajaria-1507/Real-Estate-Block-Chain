package blob

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
)

// PGStore keeps sealed objects in Postgres (table blobstore.object).
//
// It exists for hosts with no durable local disk, such as serverless
// functions, where FSStore would lose every upload on the next cold start.
// The trade-off is database size: documents are capped at MAX_UPLOAD_BYTES
// and the free Supabase tier holds 500 MB, which is plenty for a prototype
// and the wrong place for production volumes. Production should use an S3
// compatible store behind the same Store interface (doc 01 s5); the sealed
// format is shared, so objects copy across unchanged.
//
// Writes are not part of the caller's business transaction, exactly like
// FSStore: an object can exist without a row that references it, and
// app.SweepOrphans removes those.
type PGStore struct {
	pool *pgxpool.Pool
	env  *envelope
}

// NewPGStore builds a Postgres-backed store. The table comes from migration
// 00009.
func NewPGStore(pool *pgxpool.Pool, masterKey []byte, kid string) (*PGStore, error) {
	env, err := newEnvelope(masterKey, kid)
	if err != nil {
		return nil, err
	}
	return &PGStore{pool: pool, env: env}, nil
}

// Put implements Store. Keys are random UUIDs minted per upload, so a clash
// means a programming error; it is reported rather than overwritten.
func (s *PGStore) Put(ctx context.Context, key string, r io.Reader, maxBytes int64) (Stored, error) {
	sealed, st, err := s.env.sealObject(ctx, key, r, maxBytes)
	if err != nil {
		return Stored{}, err
	}
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO blobstore.object (key, sealed) VALUES ($1, $2)
		ON CONFLICT (key) DO NOTHING`, key, sealed)
	if err != nil {
		return Stored{}, fmt.Errorf("blob: store object: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return Stored{}, fmt.Errorf("blob: object %q already exists", key)
	}
	return st, nil
}

// Get implements Store.
func (s *PGStore) Get(ctx context.Context, key string) ([]byte, error) {
	if !keyPattern.MatchString(key) {
		return nil, fmt.Errorf("blob: invalid key %q", key)
	}
	var raw []byte
	err := s.pool.QueryRow(ctx, `SELECT sealed FROM blobstore.object WHERE key = $1`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("document content is no longer available")
	}
	if err != nil {
		return nil, err
	}
	return s.env.openObject(key, raw)
}

// Delete implements Store. Deleting a missing object is not an error.
func (s *PGStore) Delete(ctx context.Context, key string) error {
	if !keyPattern.MatchString(key) {
		return fmt.Errorf("blob: invalid key %q", key)
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM blobstore.object WHERE key = $1`, key)
	return err
}

// Walk implements Store. Keys are read first and fn is called afterwards, so
// fn may use the pool (SweepOrphans does) without holding a second
// connection open for the whole scan.
func (s *PGStore) Walk(ctx context.Context, fn func(key string, modTime time.Time) error) error {
	type obj struct {
		key string
		at  time.Time
	}
	rows, err := s.pool.Query(ctx, `SELECT key, created_at FROM blobstore.object ORDER BY key`)
	if err != nil {
		return err
	}
	objs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (obj, error) {
		var o obj
		return o, r.Scan(&o.key, &o.at)
	})
	if err != nil {
		return err
	}
	for _, o := range objs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := fn(o.key, o.at); err != nil {
			return err
		}
	}
	return nil
}
