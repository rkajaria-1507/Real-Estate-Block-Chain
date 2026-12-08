package integration

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/testutil"
)

type flaky struct {
	inner    chain.Anchorer
	failNext bool
	calls    []chain.Batch
}

func (f *flaky) Method() string { return "simulated" }
func (f *flaky) AnchorBatch(ctx context.Context, b chain.Batch) (chain.Receipt, error) {
	f.calls = append(f.calls, b)
	r, err := f.inner.AnchorBatch(ctx, b)
	if f.failNext {
		// the witness committed, but we "crash" before recording it
		f.failNext = false
		return chain.Receipt{}, errors.New("connection reset after commit")
	}
	return r, err
}

func TestAnchorWorkerResumesSameRangeAfterCrash(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	add := func(n int) {
		for i := 0; i < n; i++ {
			if err := db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
				_, err := ledger.Append(ctx, tx, "test", ids.New(), "recorded", map[string]any{}, nil)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(3)
	wit := &flaky{inner: chain.NewSimulated(), failNext: true}
	w := chain.NewWorker(a.Pool, wit, chain.WorkerOptions{State: "WB", BatchMax: 100, MaxWait: 0}, slog.New(slog.NewTextHandler(io.Discard, nil)))

	if _, err := w.Tick(ctx); err == nil {
		t.Fatal("first tick should report the simulated failure")
	}
	add(2) // more entries arrive while we were "down"
	n, err := w.Tick(ctx)
	if err != nil {
		t.Fatalf("resume tick: %v", err)
	}
	if n != 3 || len(wit.calls) != 2 || wit.calls[0] != wit.calls[1] {
		t.Fatalf("resume must resubmit the identical 1..3 batch; anchored %d, calls %+v", n, wit.calls)
	}
	if n, err = w.Tick(ctx); err != nil || n != 2 {
		t.Fatalf("next batch should be 4..5: n=%d err=%v", n, err)
	}
	var confirmed int
	_ = a.Pool.QueryRow(ctx, `SELECT count(*) FROM ledger.anchor WHERE status = 'confirmed'`).Scan(&confirmed)
	if confirmed != 2 {
		t.Fatalf("confirmed anchors = %d", confirmed)
	}
	// Proof for an entry verifies against its batch root.
	anc, _ := chain.AnchorFor(ctx, a.Pool, 4)
	entries, _ := ledger.Range(ctx, a.Pool, anc.FromSeq, anc.ToSeq)
	leaves := [][32]byte{entries[0].EntryHash, entries[1].EntryHash}
	root := ledger.MerkleRoot(leaves)
	if !ledger.VerifyMerkleProof(leaves[0], 0, 2, ledger.MerkleProof(leaves, 0), root) {
		t.Fatal("merkle proof for an anchored entry does not verify")
	}
}
