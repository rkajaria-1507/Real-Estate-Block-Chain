// Package integrity runs the full offline check used by cmd/ledgerctl and the
// nightly /internal/cron/verify job: the hash chain recomputed in Go and in
// SQL, and every stored document row re-hashed against its ledger entry.
package integrity

import (
	"context"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// Report is the outcome of a full check.
type Report struct {
	Intact    bool                `json:"intact"`
	Go        ledger.VerifyResult `json:"go"`
	SQL       ledger.VerifyResult `json:"sql"`
	Snapshots documents.RowCheck  `json:"snapshots"`
}

// Run performs every check. An error means a check could not run; a failed
// check is reported with Intact = false.
func Run(ctx context.Context, q db.DBTX) (Report, error) {
	var r Report
	var err error
	if r.Go, err = ledger.VerifyGo(ctx, q); err != nil {
		return r, err
	}
	if r.SQL, err = ledger.VerifySQL(ctx, q); err != nil {
		return r, err
	}
	if r.Snapshots, err = documents.VerifySnapshots(ctx, q); err != nil {
		return r, err
	}
	r.Intact = r.Go.FirstBadSeq == nil && r.SQL.FirstBadSeq == nil && len(r.Snapshots.Mismatched) == 0
	return r, nil
}
