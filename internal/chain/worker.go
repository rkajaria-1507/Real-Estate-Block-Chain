package chain

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// leaseTTL bounds how long one tick may hold the anchoring lease. It must
// exceed the slowest AnchorBatch call; if a holder dies, another worker takes
// over after it expires. An overrun is safe, only wasteful: a batch is written
// as 'submitting' before the external call and the anchor_contiguous trigger
// rejects overlapping ranges.
const leaseTTL = 2 * time.Minute

// The lease is a row (ledger.worker_lease, migration 00010), not a session
// advisory lock. Session locks break behind a transaction-mode pooler such as
// Supabase's Supavisor or PgBouncer: lock and unlock can land on different
// server connections, leaving a lock nobody releases, and anchoring would
// then stop for good while reporting "another replica is anchoring".
const leaseName = "anchor"

// Worker anchors the ledger in batches.
//
// Crash safety (a bug in doc 03 s2.5 as written): the doc builds a batch,
// calls Fabric, then records the anchor. If the process dies after Fabric
// commits but before the database write, the next run builds a NEW batch
// that starts at the same seq but (because more entries arrived meanwhile)
// ends later. The chaincode correctly rejects a different batch for an
// anchored range, and anchoring is stuck forever. Fix: the range is written
// to ledger.anchor as 'submitting' BEFORE the external call, and a restarted
// worker resubmits exactly that range first. AnchorBatch is idempotent on an
// identical batch, so the resubmission succeeds whether or not the first
// attempt committed.
type Worker struct {
	pool     *pgxpool.Pool
	anchorer Anchorer
	state    string
	batchMax int
	maxWait  time.Duration
	interval time.Duration
	log      *slog.Logger
	now      func() time.Time
}

// WorkerOptions configures a Worker.
type WorkerOptions struct {
	State    string
	BatchMax int
	MaxWait  time.Duration // anchor a partial batch once its oldest entry is this old
	Interval time.Duration
}

// NewWorker builds a worker.
func NewWorker(pool *pgxpool.Pool, a Anchorer, o WorkerOptions, log *slog.Logger) *Worker {
	return &Worker{pool: pool, anchorer: a, state: o.State, batchMax: o.BatchMax, maxWait: o.MaxWait,
		interval: o.Interval, log: log, now: time.Now}
}

// Run loops until ctx is cancelled.
func (w *Worker) Run(ctx context.Context) error {
	backoff := w.interval
	for {
		n, err := w.Tick(ctx)
		switch {
		case errors.Is(err, ErrConflict):
			w.log.Error("anchoring halted: witness disagrees with the local ledger; run `ledgerctl verify`", "err", err)
			backoff = min(backoff*2, 10*time.Minute)
		case err != nil && ctx.Err() == nil:
			w.log.Warn("anchor tick failed, will retry", "err", err, "retry_in", backoff)
			backoff = min(backoff*2, 5*time.Minute)
		default:
			backoff = w.interval
		}
		if n > 0 {
			continue // there may be more work right away
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(backoff):
		}
	}
}

// Tick does at most one batch. It returns the number of entries anchored.
func (w *Worker) Tick(ctx context.Context) (int, error) {
	holder := uuid.New()
	tag, err := w.pool.Exec(ctx, `
		UPDATE ledger.worker_lease SET holder = $2, expires_at = now() + make_interval(secs => $3)
		 WHERE name = $1 AND expires_at < now()`, leaseName, holder, leaseTTL.Seconds())
	if err != nil {
		return 0, err
	}
	if tag.RowsAffected() == 0 {
		return 0, nil // another replica is anchoring
	}
	defer func() {
		_, _ = w.pool.Exec(context.WithoutCancel(ctx), `
			UPDATE ledger.worker_lease SET expires_at = '-infinity' WHERE name = $1 AND holder = $2`, leaseName, holder)
	}()

	a, err := w.inflightOrNext(ctx)
	if err != nil || a == nil {
		return 0, err
	}
	rec, err := w.anchorer.AnchorBatch(ctx, a.batch)
	if err != nil {
		_, uerr := w.pool.Exec(ctx, `UPDATE ledger.anchor SET attempts = attempts + 1, last_error = $2 WHERE id = $1`,
			a.id, truncate(err.Error(), 1000))
		return 0, errors.Join(err, uerr)
	}
	// Encode explicitly: with default_query_exec_mode=exec (needed behind a
	// transaction-mode pooler) pgx cannot infer jsonb from a Go map.
	proof, err := json.Marshal(rec.Proof)
	if err != nil {
		return 0, err
	}
	_, err = w.pool.Exec(ctx, `UPDATE ledger.anchor SET status = 'confirmed', confirmed_at = now(), external_ref = $2,
	                                  proof = $3::jsonb, attempts = attempts + 1, last_error = NULL WHERE id = $1`,
		a.id, rec.ExternalRef, string(proof))
	if err != nil {
		return 0, err
	}
	w.log.Info("anchored ledger batch", "method", w.anchorer.Method(), "from", a.batch.FromSeq, "to", a.batch.ToSeq,
		"ref", rec.ExternalRef)
	return a.batch.EntryCount, nil
}

type pendingAnchor struct {
	id    uuid.UUID
	batch Batch
}

func (w *Worker) inflightOrNext(ctx context.Context) (*pendingAnchor, error) {
	// 1. resume an in-flight range exactly as it was recorded
	var a pendingAnchor
	var head, root []byte
	err := w.pool.QueryRow(ctx, `SELECT id, from_seq, to_seq, head_hash, merkle_root, entry_count
	                               FROM ledger.anchor WHERE method = $1 AND status = 'submitting'`, w.anchorer.Method()).
		Scan(&a.id, &a.batch.FromSeq, &a.batch.ToSeq, &head, &root, &a.batch.EntryCount)
	if err == nil {
		a.batch.State = w.state
		copy(a.batch.HeadHash[:], head)
		copy(a.batch.MerkleRoot[:], root)
		return &a, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	// 2. otherwise build the next batch from what is not anchored yet
	var lastTo int64
	if err := w.pool.QueryRow(ctx, `SELECT COALESCE(max(to_seq), 0) FROM ledger.anchor WHERE method = $1`,
		w.anchorer.Method()).Scan(&lastTo); err != nil {
		return nil, err
	}
	entries, err := ledger.Range(ctx, w.pool, lastTo+1, lastTo+int64(w.batchMax))
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	if len(entries) < w.batchMax && w.now().Sub(entries[0].RecordedAt) < w.maxWait {
		return nil, nil // wait for a fuller batch, up to maxWait
	}
	// Never anchor what we cannot vouch for: check links inside the batch
	// and to the previous entry before publishing it.
	if err := checkLinks(ctx, w.pool, entries); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrConflict, err)
	}
	leaves := make([][32]byte, len(entries))
	for i, e := range entries {
		leaves[i] = e.EntryHash
	}
	last := entries[len(entries)-1]
	a = pendingAnchor{id: ids.New(), batch: Batch{
		State: w.state, FromSeq: entries[0].Seq, ToSeq: last.Seq, HeadHash: last.EntryHash,
		MerkleRoot: ledger.MerkleRoot(leaves), EntryCount: len(entries),
	}}
	_, err = w.pool.Exec(ctx, `INSERT INTO ledger.anchor (id, method, from_seq, to_seq, head_hash, merkle_root, entry_count, status)
	                           VALUES ($1,$2,$3,$4,$5,$6,$7,'submitting')`,
		a.id, w.anchorer.Method(), a.batch.FromSeq, a.batch.ToSeq, a.batch.HeadHash[:], a.batch.MerkleRoot[:], a.batch.EntryCount)
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func checkLinks(ctx context.Context, pool *pgxpool.Pool, entries []ledger.Entry) error {
	var prev [32]byte
	if first := entries[0].Seq; first > 1 {
		before, err := ledger.Range(ctx, pool, first-1, first-1)
		if err != nil {
			return err
		}
		if len(before) != 1 {
			return fmt.Errorf("entry %d missing", first-1)
		}
		prev = before[0].EntryHash
	}
	for _, e := range entries {
		h, err := e.Recompute()
		if err != nil {
			return err
		}
		if e.PrevHash != prev || h != e.EntryHash {
			return fmt.Errorf("ledger entry %d does not verify (prev %s)", e.Seq, hex.EncodeToString(prev[:4]))
		}
		prev = e.EntryHash
	}
	return nil
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// AnchorInfo describes how a ledger entry is anchored.
type AnchorInfo struct {
	Method      string     `json:"method"`
	FromSeq     int64      `json:"fromSeq"`
	ToSeq       int64      `json:"toSeq"`
	Status      string     `json:"status"`
	ExternalRef string     `json:"externalRef,omitempty"`
	MerkleRoot  string     `json:"merkleRoot"`
	ConfirmedAt *time.Time `json:"confirmedAt,omitempty"`
}

// AnchorFor returns the anchor covering seq, if any.
func AnchorFor(ctx context.Context, pool *pgxpool.Pool, seq int64) (*AnchorInfo, error) {
	var a AnchorInfo
	var root []byte
	err := pool.QueryRow(ctx, `SELECT method, from_seq, to_seq, status, COALESCE(external_ref, ''), merkle_root, confirmed_at
	                             FROM ledger.anchor WHERE from_seq <= $1 AND to_seq >= $1
	                             ORDER BY status = 'confirmed' DESC, created_at LIMIT 1`, seq).
		Scan(&a.Method, &a.FromSeq, &a.ToSeq, &a.Status, &a.ExternalRef, &root, &a.ConfirmedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	a.MerkleRoot = hex.EncodeToString(root)
	return &a, err
}

// Recent lists the latest anchors.
func Recent(ctx context.Context, pool *pgxpool.Pool, limit int) ([]AnchorInfo, error) {
	rows, err := pool.Query(ctx, `SELECT method, from_seq, to_seq, status, COALESCE(external_ref, ''), merkle_root, confirmed_at
	                                FROM ledger.anchor ORDER BY created_at DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AnchorInfo, error) {
		var a AnchorInfo
		var root []byte
		err := r.Scan(&a.Method, &a.FromSeq, &a.ToSeq, &a.Status, &a.ExternalRef, &root, &a.ConfirmedAt)
		a.MerkleRoot = hex.EncodeToString(root)
		return a, err
	})
}
