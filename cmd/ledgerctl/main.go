// Command ledgerctl checks the ledger and its proofs.
//
//	ledgerctl verify
//	    Recomputes every hash in Go (independent of the SQL implementation)
//	    and in SQL, re-hashes every stored document row against its ledger
//	    entry, and re-verifies every signed checkpoint. Reads DATABASE_URL.
//	    Exit 0 intact, 3 not intact, 1 could not run.
//
//	ledgerctl verify-proof <bundle.json> [--file doc.pdf] [--keys ledger-keys.json]
//	                       [--tsa-roots roots.pem] [--rpc https://...]
//	    Verifies a proof bundle offline, in the seven steps of the anchoring
//	    spec, without access to our systems. --keys is the saved
//	    /.well-known/ledger-keys.json; --rpc is any public RPC of the chain
//	    the bundle names. Exit 0 every step passed, 1 a step failed, 3 no
//	    step failed but some could not be checked with what was given.
package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/ethclient"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/integrity"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/proof"
)

const usage = `usage:
  ledgerctl verify                      (reads DATABASE_URL)
  ledgerctl verify-proof <bundle.json> [--file path] [--keys ledger-keys.json] [--tsa-roots roots.pem] [--rpc url] [--json]`

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	switch args[0] {
	case "verify":
		return verifyDB(ctx, stdout, stderr)
	case "verify-proof":
		return verifyProof(ctx, args[1:], stdout, stderr)
	}
	fmt.Fprintln(stderr, usage)
	return 2
}

func verifyDB(ctx context.Context, stdout, stderr io.Writer) int {
	pool, err := db.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer pool.Close()
	rep, err := integrity.Run(ctx, pool)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	out, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Fprintln(stdout, string(out))
	if !rep.Intact {
		return 3
	}
	return 0
}

func verifyProof(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify-proof", flag.ContinueOnError)
	fs.SetOutput(stderr)
	file := fs.String("file", "", "the document the bundle is about (step 1)")
	keys := fs.String("keys", "", "saved /.well-known/ledger-keys.json (step 5)")
	roots := fs.String("tsa-roots", "", "PEM file of trusted TSA root certificates (step 6)")
	rpc := fs.String("rpc", "", "JSON-RPC URL of the chain the bundle names (step 7)")
	asJSON := fs.Bool("json", false, "print the report as JSON")
	// Accept the bundle path before or after the flags.
	var bundlePath string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		bundlePath, args = args[0], args[1:]
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if bundlePath == "" && fs.NArg() == 1 {
		bundlePath = fs.Arg(0)
	} else if fs.NArg() != 0 || bundlePath == "" {
		fmt.Fprintln(stderr, usage)
		return 2
	}

	raw, err := os.ReadFile(bundlePath) //nolint:gosec // operator-supplied path
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	b, err := proof.ParseBundle(raw)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	var o proof.VerifyOptions
	if *file != "" {
		if o.File, err = os.ReadFile(*file); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if *keys != "" {
		if o.Keys, err = proof.ReadKeysFile(*keys); err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
	}
	if *roots != "" {
		pemBytes, err := os.ReadFile(*roots)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 2
		}
		o.TSARoots = x509.NewCertPool()
		if !o.TSARoots.AppendCertsFromPEM(pemBytes) {
			fmt.Fprintln(stderr, errors.New("--tsa-roots: no PEM certificates found"))
			return 2
		}
	}
	if *rpc != "" {
		dctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		c, err := ethclient.DialContext(dctx, *rpc)
		if err != nil {
			fmt.Fprintln(stderr, "rpc:", err)
			return 2
		}
		defer c.Close()
		o.RPC = c
		ctx = dctx
	}
	rep := proof.Verify(ctx, b, o)
	return report(rep, *asJSON, stdout)
}

func report(rep proof.Report, asJSON bool, w io.Writer) int {
	if asJSON {
		out, _ := json.MarshalIndent(rep, "", "  ")
		fmt.Fprintln(w, string(out))
	} else {
		for _, s := range rep.Steps {
			fmt.Fprintf(w, "[%s] step %d, %s: %s\n", strings.ToUpper(s.Result), s.N, s.Name, s.Detail)
		}
	}
	switch {
	case rep.Failed():
		if !asJSON {
			fmt.Fprintln(w, "RESULT: FAIL")
		}
		return 1
	case !rep.Complete():
		if !asJSON {
			fmt.Fprintln(w, "RESULT: no step failed, but some were not checked (see SKIP lines)")
		}
		return 3
	}
	if !asJSON {
		fmt.Fprintln(w, "RESULT: PASS (all seven steps)")
	}
	return 0
}
