package tsa

import (
	"context"
	"crypto/sha256"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/digitorus/timestamp"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/tsa/tsatest"
)

func TestStampVerifiesTokenFromTestTSA(t *testing.T) {
	tsa := tsatest.New(t)
	w := New(tsa.URL, tsa.Roots, nil)
	cp := &chain.Checkpoint{Hash: sha256.Sum256([]byte("checkpoint body"))}
	r := &chain.Record{Status: chain.StatusPending}
	if err := w.Stamp(context.Background(), cp, r, nil); err != nil {
		t.Fatal(err)
	}
	if r.Status != chain.StatusConfirmed || len(r.Evidence) == 0 || !strings.HasPrefix(r.ExternalRef, "serial:") {
		t.Fatalf("record = %+v", r)
	}
	tok, err := Verify(r.Evidence, cp.Hash, tsa.Roots)
	if err != nil || !tok.ChainChecked || tok.TSA != "Test TSA" {
		t.Fatalf("stored token must verify offline: %+v %v", tok, err)
	}
	if _, err := Verify(r.Evidence, sha256.Sum256([]byte("other")), tsa.Roots); err == nil {
		t.Fatal("a token must not verify against another hash")
	}
	other := tsatest.New(t)
	if _, err := Verify(r.Evidence, cp.Hash, other.Roots); err == nil {
		t.Fatal("a token must not chain to an unrelated root")
	}
}

func TestStampRejectsWrongImprintAndNonce(t *testing.T) {
	for name, mut := range map[string]func(*timestamp.Timestamp){
		"imprint": func(ts *timestamp.Timestamp) { ts.HashedMessage = make([]byte, 32) },
		"nonce":   func(ts *timestamp.Timestamp) { ts.Nonce = big.NewInt(42) },
		"stale":   func(ts *timestamp.Timestamp) { ts.Time = time.Now().Add(-time.Hour) },
	} {
		t.Run(name, func(t *testing.T) {
			tsa := tsatest.New(t)
			tsa.Mutate = mut
			w := New(tsa.URL, tsa.Roots, nil)
			r := &chain.Record{Status: chain.StatusPending}
			if err := w.Stamp(context.Background(), &chain.Checkpoint{Hash: sha256.Sum256([]byte("x"))}, r, nil); err == nil {
				t.Fatal("must be rejected")
			}
			if r.Status != chain.StatusPending {
				t.Fatal("a rejected token must not confirm the witness")
			}
		})
	}
}

func TestStrictDERRejectsIndefiniteLength(t *testing.T) {
	// SEQUENCE, indefinite length, INTEGER 1, end-of-contents
	if err := strictDER([]byte{0x30, 0x80, 0x02, 0x01, 0x01, 0x00, 0x00}, 0); err == nil {
		t.Fatal("BER indefinite length must be refused")
	}
	// child claims more bytes than its parent holds
	if err := strictDER([]byte{0x30, 0x03, 0x02, 0x05, 0x01}, 0); err == nil {
		t.Fatal("overrunning child must be refused")
	}
	if err := strictDER([]byte{0x30, 0x03, 0x02, 0x01, 0x01}, 0); err != nil {
		t.Fatal(err)
	}
}
