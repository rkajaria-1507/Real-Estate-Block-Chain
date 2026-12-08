package integration

import (
	"context"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/testutil"
)

// Concurrent appenders must produce one gap-free, unforked chain, and the
// Go and SQL hash implementations must agree on every entry.
func TestLedgerConcurrentAppendsStayLinear(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	const workers, each = 16, 10
	var wg sync.WaitGroup
	errs := make(chan error, workers*each)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < each; i++ {
				errs <- db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
					_, err := ledger.Append(ctx, tx, "test", ids.New(), "recorded", map[string]any{"i": i}, nil)
					return err
				})
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	goRes, err := ledger.VerifyGo(ctx, a.Pool)
	if err != nil || goRes.FirstBadSeq != nil || goRes.Checked != workers*each {
		t.Fatalf("go verify: %+v %v", goRes, err)
	}
	sqlRes, err := ledger.VerifySQL(ctx, a.Pool)
	if err != nil || sqlRes.FirstBadSeq != nil || sqlRes.Checked != workers*each {
		t.Fatalf("sql verify: %+v %v", sqlRes, err)
	}
}

func TestLedgerRollbackLeavesNoGap(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	_ = db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
		if _, err := ledger.Append(ctx, tx, "test", ids.New(), "recorded", map[string]any{}, nil); err != nil {
			t.Fatal(err)
		}
		return context.Canceled // force rollback
	})
	err := db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
		e, err := ledger.Append(ctx, tx, "test", ids.New(), "recorded", map[string]any{}, nil)
		if err == nil && e.Seq != 1 {
			t.Fatalf("seq after rollback = %d, want 1", e.Seq)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLedgerTamperingIsDetected(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		if err := db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
			_, err := ledger.Append(ctx, tx, "test", ids.New(), "recorded", map[string]any{"i": i}, nil)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.Pool.Exec(ctx, `UPDATE ledger.entry SET event = 'withdrawn' WHERE seq = 3`); err == nil {
		t.Fatal("UPDATE on ledger.entry must be refused")
	}
	if _, err := a.Pool.Exec(ctx, `DELETE FROM ledger.entry WHERE seq = 5`); err == nil {
		t.Fatal("DELETE on ledger.entry must be refused")
	}
	// A superuser can bypass triggers; verification must still catch it.
	if _, err := a.Pool.Exec(ctx, `ALTER TABLE ledger.entry DISABLE TRIGGER ledger_entry_immutable;
		UPDATE ledger.entry SET event = 'withdrawn' WHERE seq = 3;
		ALTER TABLE ledger.entry ENABLE TRIGGER ledger_entry_immutable;`); err != nil {
		t.Fatal(err)
	}
	goRes, _ := ledger.VerifyGo(ctx, a.Pool)
	sqlRes, _ := ledger.VerifySQL(ctx, a.Pool)
	if goRes.FirstBadSeq == nil || *goRes.FirstBadSeq != 3 {
		t.Fatalf("go verify should flag seq 3: %+v", goRes)
	}
	if sqlRes.FirstBadSeq == nil || *sqlRes.FirstBadSeq != 3 {
		t.Fatalf("sql verify should flag seq 3: %+v", sqlRes)
	}
}
