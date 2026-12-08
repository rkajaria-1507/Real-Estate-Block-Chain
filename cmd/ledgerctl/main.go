// Command ledgerctl verifies the hash chain offline: it recomputes every hash
// in Go (independent of the SQL implementation) and in SQL, and exits non-zero
// on any mismatch, so it can run as a nightly job or CI step.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "verify" {
		fmt.Fprintln(os.Stderr, "usage: ledgerctl verify   (reads DATABASE_URL)")
		os.Exit(2)
	}
	ctx := context.Background()
	pool, err := db.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer pool.Close()
	goRes, err := ledger.VerifyGo(ctx, pool)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	sqlRes, err := ledger.VerifySQL(ctx, pool)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	out, _ := json.MarshalIndent(map[string]any{"go": goRes, "sql": sqlRes}, "", "  ")
	fmt.Println(string(out))
	if goRes.FirstBadSeq != nil || sqlRes.FirstBadSeq != nil {
		os.Exit(3)
	}
}
