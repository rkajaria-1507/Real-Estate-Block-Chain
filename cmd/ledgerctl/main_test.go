package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/proof"
)

func TestUsageAndInputErrors(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte(`{"v":1,"surprise":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		code int
	}{
		"no command":        {nil, 2},
		"unknown command":   {[]string{"anchor"}, 2},
		"no bundle":         {[]string{"verify-proof"}, 2},
		"two bundles":       {[]string{"verify-proof", bad, "other.json"}, 2},
		"missing bundle":    {[]string{"verify-proof", filepath.Join(dir, "none.json")}, 2},
		"malformed bundle":  {[]string{"verify-proof", bad}, 1},
		"flags first":       {[]string{"verify-proof", "--json", bad}, 1},
		"missing keys file": {[]string{"verify-proof", bad, "--keys", filepath.Join(dir, "none.json")}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			if got := run(context.Background(), tc.args, &out, &errOut); got != tc.code {
				t.Fatalf("exit %d, want %d (stderr %s)", got, tc.code, errOut.String())
			}
		})
	}
}

func TestReportExitCodes(t *testing.T) {
	steps := func(results ...string) proof.Report {
		var r proof.Report
		for i, res := range results {
			r.Steps = append(r.Steps, proof.Step{N: i + 1, Name: "s", Result: res})
		}
		return r
	}
	var out bytes.Buffer
	if got := report(steps(proof.Pass, proof.Fail, proof.Skip), false, &out); got != 1 || !strings.Contains(out.String(), "[FAIL] step 2") {
		t.Fatalf("a failed step: exit %d\n%s", got, out.String())
	}
	if got := report(steps(proof.Pass, proof.Skip), false, &out); got != 3 {
		t.Fatalf("a skipped step: exit %d", got)
	}
	all := steps(proof.Pass, proof.Pass, proof.Pass, proof.Pass, proof.Pass, proof.Pass, proof.Pass)
	if got := report(all, true, &out); got != 0 {
		t.Fatalf("all passed: exit %d", got)
	}
}
