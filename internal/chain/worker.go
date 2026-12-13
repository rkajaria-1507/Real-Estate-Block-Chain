package chain

import (
	"context"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// The lease is a row (ledger.worker_lease, migration 00010), not a session
// advisory lock: session locks break behind a transaction-mode pooler such
// as Supavisor. Every witness write is fenced on it (see store.Save), so a
// worker that overran its lease cannot write, and so cannot broadcast,
// after another worker took over.
const leaseName = "anchor"

// leaseSlack is added to the run budget for the lease TTL: one external call
// that started just before the deadline must still finish under the lease.
const leaseSlack = 90 * time.Second

// defaultPoll is how soon a witness that is waiting (and did not say when
// to come back) is looked at again.
const defaultPoll = 5 * time.Second

var errLeaseLost = errors.New("chain: anchoring lease lost; stopping this run")

// WorkerOptions configures a Worker.
type WorkerOptions struct {
	LogID    string // checkpoint log_id, e.g. "wb-records/prod"
	BatchMax int    // entries per checkpoint
	// MaxWait: a partial batch is checkpointed once its oldest entry is
	// this old; until then the worker waits for a fuller one.
	MaxWait time.Duration
	// AlertAfter: log at error level (alert=true) when the oldest entry not
	// covered by a witnessed checkpoint is older than this.
	AlertAfter time.Duration
	Redact     Redactor
}

// Worker builds checkpoints and drives witnesses.
//
// Crash safety: a checkpoint is written with its witness rows in one
// transaction before any external call; a witness persists what it is about
// to send before sending it (EVM: the signed raw transaction) and re-sends
// exactly that on retry; every witness is idempotent on the checkpoint hash.
// A crash at any point therefore leaves state that the next run completes.
type Worker struct {
	pool      *pgxpool.Pool
	signer    Signer
	witnesses []Witness
	o         WorkerOptions
	log       *slog.Logger
	now       func() time.Time
}

// NewWorker builds a worker.
func NewWorker(pool *pgxpool.Pool, s Signer, ws []Witness, o WorkerOptions, log *slog.Logger) (*Worker, error) {
	if s == nil {
		return nil, errors.New("chain: a checkpoint signer is required")
	}
	if !ValidLogID(o.LogID) {
		return nil, fmt.Errorf("chain: invalid log id %q", o.LogID)
	}
	if o.BatchMax < 1 {
		return nil, errors.New("chain: BatchMax must be positive")
	}
	if o.AlertAfter <= 0 {
		o.AlertAfter = time.Hour
	}
	seen := map[string]bool{}
	for _, w := range ws {
		if seen[w.Method()] {
			return nil, fmt.Errorf("chain: witness %q configured twice", w.Method())
		}
		seen[w.Method()] = true
	}
	return &Worker{pool: pool, signer: s, witnesses: ws, o: o, log: log, now: time.Now}, nil
}

// Methods lists the enabled witness methods.
func (w *Worker) Methods() []string {
	out := make([]string, len(w.witnesses))
	for i, x := range w.witnesses {
		out[i] = x.Method()
	}
	return out
}

// RunResult summarises one run.
type RunResult struct {
	Busy        bool           `json:"busy"` // another worker holds the lease
	Checkpoints int            `json:"checkpoints"`
	Entries     int            `json:"entries"`
	Confirmed   map[string]int `json:"confirmed"`
	Errors      int            `json:"errors"`
	Open        int            `json:"open"` // witness rows not yet confirmed or failed
}

// Run does one bounded pass, as a serverless cron call needs: build
// checkpoints until caught up, then drive every enabled witness of every
// open checkpoint until all are confirmed or budget runs out. Witness
// failures are recorded on their rows and counted; the returned error is
// for failures of the run itself (database, lost lease, ErrConflict).
func (w *Worker) Run(ctx context.Context, budget time.Duration) (RunResult, error) {
	res := RunResult{Confirmed: map[string]int{}}
	deadline := w.now().Add(budget)
	holder := uuid.New()
	tag, err := w.pool.Exec(ctx, `
		UPDATE ledger.worker_lease SET holder = $2, expires_at = now() + make_interval(secs => $3)
		 WHERE name = $1 AND expires_at < now()`, leaseName, holder, (budget + leaseSlack).Seconds())
	if err != nil {
		return res, err
	}
	if tag.RowsAffected() == 0 {
		res.Busy = true
		return res, nil
	}
	defer func() {
		_, _ = w.pool.Exec(context.WithoutCancel(ctx), `
			UPDATE ledger.worker_lease SET expires_at = '-infinity' WHERE name = $1 AND holder = $2`, leaseName, holder)
	}()
	st := &store{pool: w.pool, holder: holder}

	if err := w.ensureKey(ctx); err != nil {
		return res, err
	}
	for w.now().Before(deadline) {
		n, err := w.buildNext(ctx, holder)
		if err != nil {
			if errors.Is(err, ErrConflict) {
				w.log.Error("anchoring halted: the ledger does not verify; run `ledgerctl verify`", "err", err, "alert", true)
			}
			return res, err
		}
		if n == 0 {
			break
		}
		res.Checkpoints++
		res.Entries += n
	}
	if err := w.ensureWitnessRows(ctx); err != nil {
		return res, err
	}
	if err := w.driveWitnesses(ctx, st, deadline, &res); err != nil {
		return res, err
	}
	err = w.pool.QueryRow(ctx, `SELECT count(*) FROM ledger.witness WHERE status NOT IN ('confirmed','failed') AND method = ANY($1)`,
		w.Methods()).Scan(&res.Open)
	if err != nil {
		return res, err
	}
	w.checkLag(ctx)
	return res, nil
}

// Loop runs until ctx is cancelled (cmd/worker).
func (w *Worker) Loop(ctx context.Context, interval time.Duration) error {
	for {
		res, err := w.Run(ctx, 50*time.Second)
		switch {
		case err != nil && ctx.Err() == nil:
			w.log.Warn("anchor run failed, will retry", "err", w.o.Redact.Redact(err))
		case res.Checkpoints > 0 || len(res.Confirmed) > 0:
			w.log.Info("anchor run", "result", res)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(interval):
		}
	}
}

// ensureKey registers the signer's public key in ledger.signing_key before
// it signs anything, so every signature is checkable from the database and
// from /.well-known/ledger-keys.json.
func (w *Worker) ensureKey(ctx context.Context) error {
	der, err := x509.MarshalPKIXPublicKey(w.signer.Public())
	if err != nil {
		return err
	}
	if _, err := w.pool.Exec(ctx, `
		INSERT INTO ledger.signing_key (key_id, alg, public_key_der, valid_from) VALUES ($1, $2, $3, $4)
		ON CONFLICT DO NOTHING`, w.signer.KeyID(), Alg, der, w.now().UTC().Truncate(time.Second)); err != nil {
		return fmt.Errorf("register signing key: %w", err)
	}
	var stored []byte
	var validTo *time.Time
	err = w.pool.QueryRow(ctx, `SELECT public_key_der, valid_to FROM ledger.signing_key WHERE key_id = $1`, w.signer.KeyID()).
		Scan(&stored, &validTo)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("signing key: this public key is already registered under another key id than %q", w.signer.KeyID())
	case err != nil:
		return err
	case !slices.Equal(stored, der):
		return fmt.Errorf("signing key: key id %q is registered with a different public key", w.signer.KeyID())
	case validTo != nil && !validTo.After(w.now()):
		return fmt.Errorf("signing key %q was retired at %s", w.signer.KeyID(), validTo.Format(time.RFC3339))
	}
	return nil
}

// buildNext signs and stores the next checkpoint. It returns the number of
// entries covered (0: nothing to do yet).
func (w *Worker) buildNext(ctx context.Context, holder uuid.UUID) (int, error) {
	var lastTo int64
	var prevHash []byte
	var lastIssued time.Time
	err := w.pool.QueryRow(ctx, `SELECT to_seq, checkpoint_hash, issued_at FROM ledger.checkpoint ORDER BY to_seq DESC LIMIT 1`).
		Scan(&lastTo, &prevHash, &lastIssued)
	if errors.Is(err, pgx.ErrNoRows) {
		prevHash, err = make([]byte, 32), nil
	}
	if err != nil {
		return 0, err
	}
	entries, err := ledger.Range(ctx, w.pool, lastTo+1, lastTo+int64(w.o.BatchMax))
	if err != nil || len(entries) == 0 {
		return 0, err
	}
	if len(entries) < w.o.BatchMax && w.now().Sub(entries[0].RecordedAt) < w.o.MaxWait {
		return 0, nil // wait for a fuller batch, up to MaxWait
	}
	// Never sign what we cannot vouch for: check every link in the batch
	// and to the entry before it.
	if err := checkLinks(ctx, w.pool, entries); err != nil {
		return 0, fmt.Errorf("%w: %w", ErrConflict, err)
	}
	leaves := make([][32]byte, len(entries))
	for i, e := range entries {
		leaves[i] = e.EntryHash
	}
	last := entries[len(entries)-1]
	issued := w.now().UTC().Truncate(time.Second)
	if issued.Before(lastIssued) {
		issued = lastIssued.UTC() // clocks of two instances may differ; never go backwards
	}
	body := Body{LogID: w.o.LogID, FromSeq: entries[0].Seq, ToSeq: last.Seq, HeadHash: last.EntryHash,
		MerkleRoot: ledger.MerkleRoot(leaves), EntryCount: len(entries), IssuedAt: issued}
	copy(body.PrevCheckpointHash[:], prevHash)
	cp, err := Sign(ctx, w.signer, body)
	if err != nil {
		return 0, err
	}
	cp.ID = ids.New()
	err = db.InTx(ctx, w.pool, func(tx pgx.Tx) error {
		var held bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM ledger.worker_lease WHERE name = $1 AND holder = $2 AND expires_at > now())`,
			leaseName, holder).Scan(&held); err != nil {
			return err
		}
		if !held {
			return errLeaseLost
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO ledger.checkpoint (id, log_id, from_seq, to_seq, entry_count, head_hash, merkle_root,
			                               prev_checkpoint_hash, issued_at, body, checkpoint_hash, signature, key_id)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)`,
			cp.ID, body.LogID, body.FromSeq, body.ToSeq, body.EntryCount, body.HeadHash[:], body.MerkleRoot[:],
			body.PrevCheckpointHash[:], body.IssuedAt, cp.Raw, cp.Hash[:], cp.Signature, cp.KeyID); err != nil {
			return err
		}
		for _, m := range w.Methods() {
			if _, err := tx.Exec(ctx, `INSERT INTO ledger.witness (id, checkpoint_id, method) VALUES ($1,$2,$3)`,
				ids.New(), cp.ID, m); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("store checkpoint %d..%d: %w", body.FromSeq, body.ToSeq, err)
	}
	w.log.Info("checkpoint signed", "from", body.FromSeq, "to", body.ToSeq, "hash", cp.HashHex(), "key_id", cp.KeyID)
	return len(entries), nil
}

// ensureWitnessRows adds rows for a witness method enabled after
// checkpoints already existed, so it stamps those too (oldest first).
func (w *Worker) ensureWitnessRows(ctx context.Context) error {
	for _, m := range w.Methods() {
		if _, err := w.pool.Exec(ctx, `
			INSERT INTO ledger.witness (id, checkpoint_id, method)
			SELECT gen_random_uuid(), c.id, $1 FROM ledger.checkpoint c
			 WHERE NOT EXISTS (SELECT 1 FROM ledger.witness x WHERE x.checkpoint_id = c.id AND x.method = $1)
			ON CONFLICT (checkpoint_id, method) DO NOTHING`, m); err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) witness(method string) Witness {
	for _, x := range w.witnesses {
		if x.Method() == method {
			return x
		}
	}
	return nil
}

func (w *Worker) driveWitnesses(ctx context.Context, st *store, deadline time.Time, res *RunResult) error {
	if len(w.witnesses) == 0 {
		return nil
	}
	errored := map[string]bool{} // one failure per method per run: do not hammer a witness that is down
	cps := map[uuid.UUID]*Checkpoint{}
	for w.now().Before(deadline) && ctx.Err() == nil {
		methods := slices.DeleteFunc(w.Methods(), func(m string) bool { return errored[m] })
		if len(methods) == 0 {
			return nil
		}
		due, err := loadDue(ctx, w.pool, methods)
		if err != nil {
			return err
		}
		if len(due) == 0 {
			// Wait for the soonest waiting witness (confirmations) if it is
			// due within this run; otherwise the next run takes it.
			var next *time.Time
			if err := w.pool.QueryRow(ctx, `SELECT min(next_attempt_at) FROM ledger.witness
			                                 WHERE status NOT IN ('confirmed','failed') AND method = ANY($1)`, methods).Scan(&next); err != nil {
				return err
			}
			if next == nil || next.After(deadline.Add(-2*time.Second)) {
				return nil
			}
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(max(time.Until(*next), 200*time.Millisecond)):
			}
			continue
		}
		for _, r := range due {
			if !w.now().Before(deadline) || errored[r.Method] {
				break
			}
			cp, ok := cps[r.CheckpointID]
			if !ok {
				if cp, err = loadCheckpoint(ctx, w.pool, r.CheckpointID); err != nil {
					return err
				}
				cps[r.CheckpointID] = cp
			}
			ok, err := w.stampOne(ctx, st, cp, r)
			if err != nil {
				return err
			}
			if !ok {
				errored[r.Method] = true
				res.Errors++
			} else if r.Status == StatusConfirmed {
				res.Confirmed[r.Method]++
			}
		}
	}
	return nil
}

// stampOne runs one Stamp call and records its outcome. It returns false
// when the witness failed (recorded on the row), and an error only when the
// run must stop.
func (w *Worker) stampOne(ctx context.Context, st *store, cp *Checkpoint, r *Record) (bool, error) {
	wit := w.witness(r.Method)
	err := wit.Stamp(ctx, cp, r, st)
	if errors.Is(err, errLeaseLost) {
		return false, err
	}
	now := w.now().UTC()
	if err != nil {
		msg := w.o.Redact.Redact(err)
		attempts := r.Attempts + 1
		delay := min(15*time.Second<<min(attempts-1, 7), 30*time.Minute)
		permanent := IsPermanent(err)
		if ferr := st.recordFailure(ctx, r.ID, attempts, msg, now.Add(delay), permanent); ferr != nil {
			return false, ferr
		}
		lvl := slog.LevelWarn
		if permanent {
			lvl = slog.LevelError
		}
		w.log.Log(ctx, lvl, "witness failed", "method", r.Method, "checkpoint_from", cp.Body.FromSeq,
			"checkpoint_hash", cp.HashHex(), "attempts", attempts, "permanent", permanent, "err", msg,
			"alert", permanent || errors.Is(err, ErrConflict))
		return false, nil
	}
	r.Attempts, r.LastError = 0, ""
	if r.Status != StatusConfirmed && !r.NextAttemptAt.After(now) {
		r.NextAttemptAt = now.Add(defaultPoll)
	}
	if err := st.Save(ctx, r); err != nil {
		return false, err
	}
	if r.Status == StatusConfirmed {
		w.log.Info("checkpoint witnessed", "method", r.Method, "checkpoint_from", cp.Body.FromSeq,
			"checkpoint_hash", cp.HashHex(), "ref", r.ExternalRef)
	}
	return true, nil
}

// checkLag is the alert hook of anchoring spec s4: error-level log when the
// oldest entry not covered by a witnessed checkpoint is too old.
func (w *Worker) checkLag(ctx context.Context) {
	if len(w.witnesses) == 0 {
		return
	}
	to, err := WitnessedTo(ctx, w.pool)
	if err != nil {
		return
	}
	var at time.Time
	if err := w.pool.QueryRow(ctx, `SELECT recorded_at FROM ledger.entry WHERE seq = $1`, to+1).Scan(&at); err != nil {
		return // nothing unwitnessed
	}
	if age := w.now().Sub(at); age > w.o.AlertAfter {
		w.log.Error("ledger entries are unwitnessed for too long", "alert", true, "oldest_unwitnessed_seq", to+1,
			"age", age.Round(time.Second).String(), "threshold", w.o.AlertAfter.String())
	}
}

// WitnessedTo is the highest seq such that every checkpoint up to it has at
// least one confirmed witness (0 if none).
func WitnessedTo(ctx context.Context, q db.DBTX) (int64, error) {
	var to int64
	err := q.QueryRow(ctx, `
		SELECT COALESCE(
		         (SELECT min(c.from_seq) - 1 FROM ledger.checkpoint c
		           WHERE NOT EXISTS (SELECT 1 FROM ledger.witness w WHERE w.checkpoint_id = c.id AND w.status = 'confirmed')),
		         (SELECT max(to_seq) FROM ledger.checkpoint),
		         0)`).Scan(&to)
	return to, err
}

func checkLinks(ctx context.Context, q db.DBTX, entries []ledger.Entry) error {
	var prev [32]byte
	if first := entries[0].Seq; first > 1 {
		before, err := ledger.Range(ctx, q, first-1, first-1)
		if err != nil {
			return err
		}
		if len(before) != 1 {
			return fmt.Errorf("entry %d missing", first-1)
		}
		prev = before[0].EntryHash
	}
	for i, e := range entries {
		if e.Seq != entries[0].Seq+int64(i) {
			return fmt.Errorf("gap in ledger before entry %d", e.Seq)
		}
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

// ---------------------------------------------------------------- storage

const witnessCols = `w.id, w.checkpoint_id, w.method, w.status, COALESCE(w.external_ref, ''), w.proof, w.evidence, w.raw_tx,
	w.tx_hashes, w.nonce, w.attempts, COALESCE(w.last_error, ''), w.next_attempt_at, w.submitted_at, w.confirmed_at`

func scanRecord(row pgx.Row) (*Record, error) {
	var r Record
	var proof []byte
	if err := row.Scan(&r.ID, &r.CheckpointID, &r.Method, &r.Status, &r.ExternalRef, &proof, &r.Evidence, &r.RawTx,
		&r.TxHashes, &r.Nonce, &r.Attempts, &r.LastError, &r.NextAttemptAt, &r.SubmittedAt, &r.ConfirmedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(proof, &r.Proof); err != nil {
		return nil, fmt.Errorf("witness %s: proof: %w", r.ID, err)
	}
	if r.Proof == nil {
		r.Proof = map[string]any{}
	}
	return &r, nil
}

func loadDue(ctx context.Context, q db.DBTX, methods []string) ([]*Record, error) {
	rows, err := q.Query(ctx, `SELECT `+witnessCols+`
		  FROM ledger.witness w JOIN ledger.checkpoint c ON c.id = w.checkpoint_id
		 WHERE w.status IN ('pending','submitting','submitted') AND w.method = ANY($1) AND w.next_attempt_at <= now()
		 ORDER BY c.from_seq, w.method LIMIT 50`, methods)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*Record, error) { return scanRecord(r) })
}

// WitnessesOf returns the witness rows of a checkpoint.
func WitnessesOf(ctx context.Context, q db.DBTX, checkpointID uuid.UUID) ([]*Record, error) {
	rows, err := q.Query(ctx, `SELECT `+witnessCols+` FROM ledger.witness w WHERE w.checkpoint_id = $1 ORDER BY w.method`, checkpointID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (*Record, error) { return scanRecord(r) })
}

func loadCheckpoint(ctx context.Context, q db.DBTX, id uuid.UUID) (*Checkpoint, error) {
	return scanCheckpoint(q.QueryRow(ctx, `SELECT id, body, checkpoint_hash, signature, key_id FROM ledger.checkpoint WHERE id = $1`, id))
}

// CheckpointCovering returns the checkpoint whose range holds seq, or nil.
func CheckpointCovering(ctx context.Context, q db.DBTX, seq int64) (*Checkpoint, error) {
	cp, err := scanCheckpoint(q.QueryRow(ctx, `SELECT id, body, checkpoint_hash, signature, key_id FROM ledger.checkpoint
	                                            WHERE from_seq <= $1 AND to_seq >= $1`, seq))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return cp, err
}

func scanCheckpoint(row pgx.Row) (*Checkpoint, error) {
	var cp Checkpoint
	var hash []byte
	if err := row.Scan(&cp.ID, &cp.Raw, &hash, &cp.Signature, &cp.KeyID); err != nil {
		return nil, err
	}
	b, err := ParseBody(cp.Raw)
	if err != nil {
		return nil, fmt.Errorf("checkpoint %s: %w", cp.ID, err)
	}
	cp.Body, cp.IssuedAt = b, b.IssuedAt
	copy(cp.Hash[:], hash)
	return &cp, nil
}

// store implements Store with every write fenced on the lease.
type store struct {
	pool   *pgxpool.Pool
	holder uuid.UUID
}

const leaseFence = ` AND EXISTS (SELECT 1 FROM ledger.worker_lease l WHERE l.name = 'anchor' AND l.holder = $%d AND l.expires_at > now())`

func (s *store) Save(ctx context.Context, r *Record) error {
	proof, err := json.Marshal(r.Proof)
	if err != nil {
		return err
	}
	hashes := r.TxHashes
	if hashes == nil {
		hashes = []string{}
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE ledger.witness w SET status = $2, external_ref = NULLIF($3, ''), proof = $4::jsonb, evidence = $5,
		       raw_tx = $6, tx_hashes = $7, nonce = $8, attempts = $9, last_error = NULLIF($10, ''),
		       next_attempt_at = $11, submitted_at = $12, confirmed_at = $13
		 WHERE w.id = $1`+fmt.Sprintf(leaseFence, 14),
		r.ID, r.Status, r.ExternalRef, string(proof), r.Evidence, r.RawTx, hashes, r.Nonce, r.Attempts,
		truncate(r.LastError, 1000), r.NextAttemptAt, r.SubmittedAt, r.ConfirmedAt, s.holder)
	if err != nil {
		return fmt.Errorf("save witness %s: %w", r.ID, err)
	}
	if tag.RowsAffected() == 0 {
		return errLeaseLost
	}
	return nil
}

func (s *store) recordFailure(ctx context.Context, id uuid.UUID, attempts int, msg string, next time.Time, permanent bool) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE ledger.witness w SET attempts = $2, last_error = $3, next_attempt_at = $4,
		       status = CASE WHEN $5 THEN 'failed' ELSE status END
		 WHERE w.id = $1`+fmt.Sprintf(leaseFence, 6), id, attempts, truncate(msg, 1000), next, permanent, s.holder)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return errLeaseLost
	}
	return nil
}

func (s *store) MaxOpenNonce(ctx context.Context, method, account string) (*int64, error) {
	var n *int64
	err := s.pool.QueryRow(ctx, `SELECT max(nonce) FROM ledger.witness
	                              WHERE method = $1 AND status IN ('submitting','submitted') AND proof->>'from' = $2`,
		method, account).Scan(&n)
	return n, err
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	// cut on a rune boundary so the column stays valid UTF-8
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
