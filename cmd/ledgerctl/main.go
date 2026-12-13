// Command ledgerctl verifies the hash chain offline: it recomputes every hash
// in Go (independent of the SQL implementation) and in SQL, re-hashes every
// stored document row against its ledger entry, and exits non-zero on any
// mismatch, so it can run as a nightly job or CI step.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/integrity"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "verify" {
		fmt.Fprintln(os.Stderr, "usage: ledgerctl verify   (reads DATABASE_URL)")
		os.Exit(2)
	}
	os.Exit(run())
}

func run() int {
	ctx := context.Background()
	pool, err := db.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer pool.Close()
	rep, err := integrity.Run(ctx, pool)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	out, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(out))
	if !rep.Intact {
		return 3
	}
	return 0
}
