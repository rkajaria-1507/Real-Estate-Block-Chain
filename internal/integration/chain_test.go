package integration

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/evm/evmtest"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/tsa"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/tsa/tsatest"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/integrity"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/proof"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/testutil"
)

func appendEntries(t *testing.T, a *app.App, n int) {
	t.Helper()
	ctx := context.Background()
	for i := 0; i < n; i++ {
		if err := db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
			_, err := ledger.Append(ctx, tx, "test", ids.New(), "recorded", map[string]any{"i": i}, nil)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func worker(t *testing.T, a *app.App, batch int, ws ...chain.Witness) *chain.Worker {
	t.Helper()
	s, err := chain.NewEphemeralSigner()
	if err != nil {
		t.Fatal(err)
	}
	w, err := chain.NewWorker(a.Pool, s, ws, chain.WorkerOptions{LogID: "wb-records/test", BatchMax: batch}, discard())
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// The full launch path: signed checkpoints, an RFC 3161 TSA and the Base
// contract (simulated chain), then an offline proof bundle that passes all
// the steps it can.
func TestCheckpointsWitnessedByTSAAndEVMEndToEnd(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	appendEntries(t, a, 5)
	ts := tsatest.New(t)
	ch := evmtest.New(t)
	a.SetWitnesses(tsa.New(ts.URL, ts.Roots, nil), ch.Witness(t, 3))
	w, err := a.AnchorWorker(ctx)
	if err != nil {
		t.Fatal(err)
	}

	res, err := w.Run(ctx, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.Checkpoints != 1 || res.Entries != 5 || res.Confirmed["rfc3161"] != 1 || res.Confirmed["evm"] != 0 {
		t.Fatalf("first run = %+v", res)
	}
	// The TSA witnessed it, so the entry already counts as anchored.
	if st, _ := proof.For(ctx, a.Pool, 2); st.Status != "anchored" {
		t.Fatalf("status = %+v", st)
	}
	ch.Commit(5)
	res, err = w.Run(ctx, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if res.Confirmed["evm"] != 1 || res.Open != 0 {
		t.Fatalf("second run = %+v", res)
	}
	if ch.Sent(t) != 2 { // deploy + one anchor
		t.Fatalf("submitter sent %d transactions", ch.Sent(t))
	}

	// More entries: a second checkpoint chained to the first.
	appendEntries(t, a, 2)
	if res, err = w.Run(ctx, time.Second); err != nil || res.Checkpoints != 1 {
		t.Fatalf("third run = %+v %v", res, err)
	}
	var prevOK bool
	if err := a.Pool.QueryRow(ctx, `SELECT c2.prev_checkpoint_hash = c1.checkpoint_hash AND c2.from_seq = 6
	                                   FROM ledger.checkpoint c1, ledger.checkpoint c2 WHERE c1.from_seq = 1 AND c2.from_seq > 1`).
		Scan(&prevOK); err != nil || !prevOK {
		t.Fatalf("second checkpoint must chain to the first: %v", err)
	}

	b, err := proof.BuildBundle(ctx, a.Pool, 3, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := a.LedgerKeys(ctx)
	if err != nil || len(keys.Keys) != 1 || len(keys.EVM) != 1 {
		t.Fatalf("keys = %+v %v", keys, err)
	}
	rep := proof.Verify(ctx, b, proof.VerifyOptions{Keys: &keys, TSARoots: ts.Roots, RPC: ch.Client})
	for _, s := range rep.Steps {
		want := proof.Pass
		if s.N <= 2 {
			want = proof.Skip // a bare entry has no file or payload
		}
		if s.Result != want {
			t.Errorf("step %d %s = %s (%s), want %s", s.N, s.Name, s.Result, s.Detail, want)
		}
	}

	// Tampering with the bundle is caught at the right step.
	bad := *b
	bad.Checkpoint.Body = []byte(strings.Replace(string(b.Checkpoint.Body), `"entry_count":5`, `"entry_count":4`, 1))
	if rep := proof.Verify(ctx, &bad, proof.VerifyOptions{Keys: &keys}); !rep.Failed() {
		t.Fatal("an edited checkpoint body must fail")
	}
	rep = proof.Verify(ctx, b, proof.VerifyOptions{Keys: &proof.LedgerKeys{}})
	if !rep.Failed() {
		t.Fatal("a signature by an unpublished key must fail")
	}

	// The nightly check covers checkpoints too.
	rp, err := integrity.Run(ctx, a.Pool)
	if err != nil || !rp.Intact || rp.Checkpoints.Checked != 2 {
		t.Fatalf("integrity = %+v %v", rp, err)
	}
}

// killAfterSave persists what the witness saves, then "dies" before the
// witness can broadcast: the stored raw transaction must be what goes out.
type killAfterSave struct {
	chain.Witness
	armed bool
}

type killingStore struct {
	chain.Store
	k *killAfterSave
}

func (s killingStore) Save(ctx context.Context, r *chain.Record) error {
	if err := s.Store.Save(ctx, r); err != nil {
		return err
	}
	if s.k.armed && r.Status == chain.StatusSubmitting {
		s.k.armed = false
		return errors.New("process killed after saving the signed transaction")
	}
	return nil
}

func (k *killAfterSave) Stamp(ctx context.Context, cp *chain.Checkpoint, r *chain.Record, st chain.Store) error {
	return k.Witness.Stamp(ctx, cp, r, killingStore{Store: st, k: k})
}

func TestWorkerCrashBetweenSignAndBroadcastResumes(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	appendEntries(t, a, 3)
	ch := evmtest.New(t)
	k := &killAfterSave{Witness: ch.Witness(t, 1), armed: true}
	w := worker(t, a, 100, k)
	if _, err := w.Run(ctx, 500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	var status string
	var hashes []string
	var attempts int
	if err := a.Pool.QueryRow(ctx, `SELECT status, tx_hashes, attempts FROM ledger.witness WHERE method = 'evm'`).
		Scan(&status, &hashes, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != "submitting" || len(hashes) != 1 || attempts != 1 {
		t.Fatalf("after the crash: %s %v attempts=%d", status, hashes, attempts)
	}
	ch.Commit(1)
	if ch.Sent(t) != 1 {
		t.Fatal("nothing may be broadcast before the restart")
	}
	_, _ = a.Pool.Exec(ctx, `UPDATE ledger.witness SET next_attempt_at = now()`)
	for i := 0; i < 5; i++ {
		if _, err := w.Run(ctx, 300*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		ch.Commit(2)
	}
	var ref string
	if err := a.Pool.QueryRow(ctx, `SELECT status, tx_hashes, COALESCE(external_ref,'') FROM ledger.witness WHERE method = 'evm'`).
		Scan(&status, &hashes, &ref); err != nil {
		t.Fatal(err)
	}
	if status != "confirmed" || len(hashes) != 1 || ref != hashes[0] || ch.Sent(t) != 2 {
		t.Fatalf("resume must send the stored transaction once: %s %v ref=%s sent=%d", status, hashes, ref, ch.Sent(t))
	}
}

// leaseThief takes the lease away in the middle of a stamp.
type leaseThief struct {
	a *app.App
}

func (leaseThief) Method() string { return chain.MethodSimulated }
func (l leaseThief) Stamp(ctx context.Context, cp *chain.Checkpoint, r *chain.Record, st chain.Store) error {
	if _, err := l.a.Pool.Exec(ctx, `UPDATE ledger.worker_lease SET holder = gen_random_uuid(), expires_at = now() + interval '1 hour'`); err != nil {
		return err
	}
	r.Status = chain.StatusSubmitting
	return st.Save(ctx, r)
}

func TestWitnessWritesAreFencedByTheLease(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	appendEntries(t, a, 1)
	w := worker(t, a, 10, leaseThief{a: a})
	if _, err := w.Run(ctx, time.Second); err == nil || !strings.Contains(err.Error(), "lease") {
		t.Fatalf("a worker that lost its lease must stop: %v", err)
	}
	var status string
	_ = a.Pool.QueryRow(ctx, `SELECT status FROM ledger.witness`).Scan(&status)
	if status != "pending" {
		t.Fatalf("a fenced write must not land: %s", status)
	}
}

func TestConcurrentRunsBuildOneChainOfCheckpoints(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	appendEntries(t, a, 20)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := worker(t, a, 3, chain.NewSimulated())
			_, _ = w.Run(ctx, time.Second)
		}()
	}
	wg.Wait()
	w := worker(t, a, 3, chain.NewSimulated())
	for i := 0; i < 3; i++ {
		if _, err := w.Run(ctx, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	rp, err := integrity.Run(ctx, a.Pool)
	if err != nil || !rp.Intact {
		t.Fatalf("integrity = %+v %v", rp, err)
	}
	var covered int64
	_ = a.Pool.QueryRow(ctx, `SELECT COALESCE(sum(entry_count), 0) FROM ledger.checkpoint`).Scan(&covered)
	if covered != 20 {
		t.Fatalf("checkpoints cover %d of 20 entries", covered)
	}
}

func TestCheckpointTablesAreAppendOnlyForTheServingRole(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	appendEntries(t, a, 2)
	if _, err := worker(t, a, 10, chain.NewSimulated()).Run(ctx, time.Second); err != nil {
		t.Fatal(err)
	}
	asApp := func(sql string) error {
		return db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SET LOCAL ROLE registry_app`); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, sql)
			return err
		})
	}
	for _, sql := range []string{
		`UPDATE ledger.checkpoint SET key_id = key_id`,
		`DELETE FROM ledger.checkpoint`,
		`DELETE FROM ledger.witness`,
		`UPDATE ledger.witness SET checkpoint_id = checkpoint_id`,
		`UPDATE ledger.witness SET status = 'pending'`, // confirmed is final
		`UPDATE ledger.signing_key SET public_key_der = public_key_der`,
		`INSERT INTO ledger.anchor (id, method, from_seq, to_seq, head_hash, merkle_root, entry_count, status)
		   VALUES (gen_random_uuid(), 'simulated', 1, 1, '\x00', '\x00', 1, 'submitting')`,
	} {
		if err := asApp(sql); err == nil {
			t.Errorf("serving role must not be able to: %s", sql)
		}
	}
	// Even the owner cannot rewrite a checkpoint or fork the chain of them.
	if _, err := a.Pool.Exec(ctx, `UPDATE ledger.checkpoint SET signature = signature`); err == nil {
		t.Error("checkpoints must be immutable")
	}
	_, err := a.Pool.Exec(ctx, `INSERT INTO ledger.checkpoint (id, log_id, from_seq, to_seq, entry_count, head_hash, merkle_root,
	        prev_checkpoint_hash, issued_at, body, checkpoint_hash, signature, key_id)
	    SELECT gen_random_uuid(), log_id, from_seq, to_seq, entry_count, head_hash, merkle_root, prev_checkpoint_hash,
	           issued_at, body || ' '::bytea, sha256(body || ' '::bytea), signature, key_id FROM ledger.checkpoint`)
	if err == nil {
		t.Error("a second checkpoint over the same range must be refused")
	}
	// tx_hashes only grows.
	if _, err := a.Pool.Exec(ctx, `INSERT INTO ledger.witness (id, checkpoint_id, method, tx_hashes)
	                                SELECT gen_random_uuid(), id, 'evm', '{0xaa,0xbb}' FROM ledger.checkpoint`); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Pool.Exec(ctx, `UPDATE ledger.witness SET tx_hashes = '{0xbb}' WHERE method = 'evm'`); err == nil {
		t.Error("tx_hashes must be append-only")
	}
	if _, err := a.Pool.Exec(ctx, `UPDATE ledger.witness SET tx_hashes = '{0xaa,0xbb,0xcc}' WHERE method = 'evm'`); err != nil {
		t.Errorf("appending a hash must work: %v", err)
	}
}

func TestTamperedCheckpointIsDetected(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	appendEntries(t, a, 3)
	if _, err := worker(t, a, 10, chain.NewSimulated()).Run(ctx, time.Second); err != nil {
		t.Fatal(err)
	}
	// A superuser bypasses the triggers and swaps the signature.
	_, err := a.Pool.Exec(ctx, `
		ALTER TABLE ledger.checkpoint DISABLE TRIGGER checkpoint_immutable;
		UPDATE ledger.checkpoint SET signature = '\x3006020101020101';
		ALTER TABLE ledger.checkpoint ENABLE TRIGGER checkpoint_immutable;`)
	if err != nil {
		t.Fatal(err)
	}
	rp, err := integrity.Run(ctx, a.Pool)
	if err != nil || rp.Intact || rp.Checkpoints.FirstBadFromSeq == nil {
		t.Fatalf("a forged signature must be reported: %+v %v", rp.Checkpoints, err)
	}
}

func TestUnwitnessedEntriesRaiseAnAlert(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	appendEntries(t, a, 1)
	var buf bytes.Buffer
	var mu sync.Mutex
	log := slog.New(slog.NewJSONHandler(&lockedWriter{w: &buf, mu: &mu}, nil))
	s, _ := chain.NewEphemeralSigner()
	failing := &failingWitness{}
	w, err := chain.NewWorker(a.Pool, s, []chain.Witness{failing},
		chain.WorkerOptions{LogID: "wb-records/test", BatchMax: 10, AlertAfter: time.Nanosecond}, log)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Run(ctx, 500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	out := buf.String()
	mu.Unlock()
	if !strings.Contains(out, `"level":"ERROR","msg":"ledger entries are unwitnessed for too long"`) || !strings.Contains(out, `"alert":true`) {
		t.Fatalf("expected an error-level alert, got:\n%s", out)
	}
	if !strings.Contains(out, `"permanent":true`) {
		t.Fatalf("a conflict must be logged as permanent:\n%s", out)
	}
	var status string
	_ = a.Pool.QueryRow(ctx, `SELECT status FROM ledger.witness`).Scan(&status)
	if status != "failed" {
		t.Fatalf("a conflicting witness must be marked failed, got %s", status)
	}
}

type failingWitness struct{}

func (failingWitness) Method() string { return chain.MethodRFC3161 }
func (failingWitness) Stamp(context.Context, *chain.Checkpoint, *chain.Record, chain.Store) error {
	return chain.ErrConflict
}

type lockedWriter struct {
	w  io.Writer
	mu *sync.Mutex
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
