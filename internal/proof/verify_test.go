package proof

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/tsa"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/tsa/tsatest"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
)

type fixture struct {
	bundle *Bundle
	keys   *LedgerKeys
	file   []byte
	tsa    *tsatest.TSA
}

// newFixture builds, without a database, a five-entry ledger, a signed
// checkpoint over it, an RFC 3161 stamp from a test TSA and the bundle for
// entry 3, the way BuildBundle lays it out.
func newFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	file := []byte("%PDF-1.7 sale deed, Mouza Rajarhat, Dag 1142")
	fileSum := sha256.Sum256(file)
	payload := map[string]any{
		"contentSha256": hex.EncodeToString(fileSum[:]),
		"title":         "Deed of sale", // JCS keeps U+2028 literal
		"pages":         int64(12),
	}
	ph, canon, err := ledger.PayloadHash(payload)
	if err != nil {
		t.Fatal(err)
	}
	const target = 3
	var (
		prev    [32]byte
		leaves  [][32]byte
		entries []BundleEntry
		t0      = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	)
	for seq := int64(1); seq <= 5; seq++ {
		p := sha256.Sum256([]byte{byte(seq)})
		if seq == target {
			p = ph
		}
		e := BundleEntry{Seq: seq, RecordedAt: t0.Add(time.Duration(seq) * time.Second), EntityType: "source_snapshot",
			EntityID: uuid.New(), Event: "recorded", PayloadSHA256: hex.EncodeToString(p[:]), PrevHash: hex.EncodeToString(prev[:])}
		h, err := ledger.ComputeHash(prev, seq, e.RecordedAt, e.EntityType, e.EntityID, e.Event, p)
		if err != nil {
			t.Fatal(err)
		}
		e.EntryHash = hex.EncodeToString(h[:])
		entries, leaves, prev = append(entries, e), append(leaves, h), h
	}
	signer, err := chain.NewEphemeralSigner()
	if err != nil {
		t.Fatal(err)
	}
	cp, err := chain.Sign(ctx, signer, chain.Body{LogID: "wb-records/test", FromSeq: 1, ToSeq: 5, HeadHash: prev,
		MerkleRoot: ledger.MerkleRoot(leaves), EntryCount: 5, IssuedAt: t0.Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	cp.KeyID = signer.KeyID()

	srv := tsatest.New(t)
	rec := &chain.Record{Method: chain.MethodRFC3161}
	if err := tsa.New(srv.URL, srv.Roots, nil).Stamp(ctx, cp, rec, nil); err != nil {
		t.Fatal(err)
	}
	var audit []string
	for _, h := range ledger.MerkleProof(leaves, target-1) {
		audit = append(audit, hex.EncodeToString(h[:]))
	}
	pemKey, err := chain.PublicKeyPEM(signer.Public())
	if err != nil {
		t.Fatal(err)
	}
	return fixture{
		file: file, tsa: srv,
		keys: &LedgerKeys{LogID: "wb-records/test", Keys: []PublishedKey{{KeyID: signer.KeyID(), Alg: chain.Alg,
			PublicKeyPEM: pemKey, ValidFrom: t0}}},
		bundle: &Bundle{
			V:          BundleVersion,
			Subject:    &Subject{Kind: "source_snapshot", ID: entries[target-1].EntityID, FileSHA256: hex.EncodeToString(fileSum[:])},
			Payload:    canon,
			Entry:      entries[target-1],
			Inclusion:  BundleInclusion{LeafIndex: target - 1, TreeSize: 5, AuditPath: audit},
			Checkpoint: BundleCheckpoint{Body: cp.Raw, Hash: cp.HashHex(), Sig: BundleSig{Alg: chain.Alg, KeyID: signer.KeyID(), Value: base64.StdEncoding.EncodeToString(cp.Signature)}},
			Witnesses:  []BundleWitness{{Type: chain.MethodRFC3161, TSA: srv.URL, TokenDERB64: base64.StdEncoding.EncodeToString(rec.Evidence)}},
			Notice:     Notice,
		},
	}
}

func results(r Report) map[int]string {
	m := map[int]string{}
	for _, s := range r.Steps {
		if s.Result == Fail || m[s.N] == "" {
			m[s.N] = s.Result
		}
	}
	return m
}

func TestVerifyOfflineAllPass(t *testing.T) {
	f := newFixture(t)
	r := Verify(context.Background(), f.bundle, VerifyOptions{File: f.file, Keys: f.keys, TSARoots: f.tsa.Roots})
	got := results(r)
	for n := 1; n <= 6; n++ {
		if got[n] != Pass {
			t.Errorf("step %d = %s; report %+v", n, got[n], r.Steps)
		}
	}
	if got[7] != Skip || r.Failed() || r.Complete() {
		t.Fatalf("step 7 must be skipped without an EVM witness: %+v", r.Steps)
	}

	// Without --file, --keys or --tsa-roots the same steps skip, not pass.
	got = results(Verify(context.Background(), f.bundle, VerifyOptions{}))
	if got[1] != Skip || got[5] != Skip || got[6] != Skip || got[2] != Pass || got[3] != Pass || got[4] != Pass {
		t.Fatalf("minimal options: %v", got)
	}
}

// The bundle survives its JSON round trip: what ledgerctl reads is what
// the API wrote.
func TestVerifyAfterJSONRoundTrip(t *testing.T) {
	f := newFixture(t)
	raw, err := json.Marshal(f.bundle)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ParseBundle(raw)
	if err != nil {
		t.Fatal(err)
	}
	if r := Verify(context.Background(), b, VerifyOptions{File: f.file, Keys: f.keys, TSARoots: f.tsa.Roots}); r.Failed() {
		t.Fatalf("%+v", r.Steps)
	}
	if _, err := ParseBundle([]byte(strings.Replace(string(raw), `"v":1`, `"v":1,"extra":true`, 1))); err == nil {
		t.Fatal("unknown fields must be refused")
	}
}

func TestVerifyDetectsTampering(t *testing.T) {
	for name, tc := range map[string]struct {
		mut  func(*fixture)
		step int
	}{
		"other file": {func(f *fixture) { f.file = append(f.file, ' ') }, 1},
		"subject hash": {func(f *fixture) {
			f.bundle.Subject.FileSHA256 = strings.Repeat("0", 64)
		}, 1},
		"payload edited": {func(f *fixture) {
			f.bundle.Payload = []byte(strings.Replace(string(f.bundle.Payload), `"pages":12`, `"pages":13`, 1))
		}, 2},
		"entry time": {func(f *fixture) { f.bundle.Entry.RecordedAt = f.bundle.Entry.RecordedAt.Add(time.Second) }, 3},
		"leaf index": {func(f *fixture) { f.bundle.Inclusion.LeafIndex = 1 }, 4},
		"audit path": {func(f *fixture) {
			f.bundle.Inclusion.AuditPath[0] = strings.Repeat("ab", 32)
		}, 4},
		"body edited": {func(f *fixture) {
			f.bundle.Checkpoint.Body = []byte(strings.Replace(string(f.bundle.Checkpoint.Body), "wb-records/test", "wb-records/tesu", 1))
		}, 5},
		"signature": {func(f *fixture) {
			sig, _ := base64.StdEncoding.DecodeString(f.bundle.Checkpoint.Sig.Value)
			sig[len(sig)-1] ^= 1
			f.bundle.Checkpoint.Sig.Value = base64.StdEncoding.EncodeToString(sig)
		}, 5},
		"key not yet valid": {func(f *fixture) { f.keys.Keys[0].ValidFrom = time.Now() }, 5},
		"unknown key":       {func(f *fixture) { f.bundle.Checkpoint.Sig.KeyID = "ck-other" }, 5},
		"other tsa root":    {func(f *fixture) { f.tsa.Roots = tsatest.New(t).Roots }, 6},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tc.mut(&f)
			r := Verify(context.Background(), f.bundle, VerifyOptions{File: f.file, Keys: f.keys, TSARoots: f.tsa.Roots})
			if got := results(r); got[tc.step] != Fail {
				t.Fatalf("step %d = %s, want fail: %+v", tc.step, got[tc.step], r.Steps)
			}
		})
	}
}
