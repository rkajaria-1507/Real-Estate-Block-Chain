package evm

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/asn1"
	"errors"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi/bind/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/eth/ethconfig"
	"github.com/ethereum/go-ethereum/ethclient/simulated"
	"github.com/ethereum/go-ethereum/node"
	"github.com/ethereum/go-ethereum/params"
	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/evm/anchorcontract"
)

// memStore records every Save, as the database would.
type memStore struct {
	saved map[uuid.UUID]chain.Record
	saves int
}

func newMemStore() *memStore { return &memStore{saved: map[uuid.UUID]chain.Record{}} }

func (m *memStore) Save(_ context.Context, r *chain.Record) error {
	c := *r
	c.TxHashes = slices.Clone(r.TxHashes)
	c.RawTx = slices.Clone(r.RawTx)
	m.saved[r.ID] = c
	m.saves++
	return nil
}

func (m *memStore) MaxOpenNonce(_ context.Context, _, account string) (*int64, error) {
	var out *int64
	for _, r := range m.saved {
		if (r.Status == chain.StatusSubmitting || r.Status == chain.StatusSubmitted) && r.Nonce != nil && r.Proof["from"] == account {
			if out == nil || *r.Nonce > *out {
				n := *r.Nonce
				out = &n
			}
		}
	}
	return out, nil
}

type rig struct {
	t        *testing.T
	sim      *simulated.Backend
	client   simulated.Client
	key      *ecdsa.PrivateKey
	contract common.Address
}

func newRig(t *testing.T, opts ...func(*rigOpts)) *rig {
	t.Helper()
	o := rigOpts{}
	for _, f := range opts {
		f(&o)
	}
	key, _ := crypto.GenerateKey()
	admin, _ := crypto.GenerateKey()
	addr := crypto.PubkeyToAddress(key.PublicKey)
	alloc := types.GenesisAlloc{
		addr:                                    {Balance: new(big.Int).Mul(big.NewInt(100), big.NewInt(params.Ether))},
		crypto.PubkeyToAddress(admin.PublicKey): {Balance: big.NewInt(params.Ether)},
	}
	sim := simulated.NewBackend(alloc, o.simOpts...)
	t.Cleanup(func() { _ = sim.Close() })
	r := &rig{t: t, sim: sim, client: sim.Client(), key: key}
	submitter := addr
	if o.otherSubmitter {
		submitter = crypto.PubkeyToAddress(admin.PublicKey)
	}
	auth := bind.NewKeyedTransactor(key, big.NewInt(SimulatedEVM))
	c := anchorcontract.NewCheckpointAnchor()
	caddr, _, err := bind.DeployContract(auth, common.FromHex(anchorcontract.CheckpointAnchorMetaData.Bin), r.client,
		c.PackConstructor(crypto.PubkeyToAddress(admin.PublicKey), submitter))
	if err != nil {
		t.Fatal(err)
	}
	sim.Commit()
	r.contract = caddr
	return r
}

type rigOpts struct {
	simOpts        []func(*node.Config, *ethconfig.Config)
	otherSubmitter bool
}

func (r *rig) witness(conf uint64) *Witness {
	w, err := New(r.client, NewKeySignerFrom(r.key), Config{ChainID: SimulatedEVM, Contract: r.contract,
		Confirmations: conf, ReplaceAfter: time.Hour})
	if err != nil {
		r.t.Fatal(err)
	}
	return w
}

func (r *rig) commit(n int) {
	for range n {
		r.sim.Commit()
	}
}

func checkpoint(s string) *chain.Checkpoint {
	return &chain.Checkpoint{Hash: sha256.Sum256([]byte(s))}
}

func pending() *chain.Record {
	return &chain.Record{ID: uuid.New(), Method: chain.MethodEVM, Status: chain.StatusPending, Proof: map[string]any{}}
}

// drive stamps until confirmed, committing a block between calls.
func drive(t *testing.T, r *rig, w *Witness, cp *chain.Checkpoint, rec *chain.Record, st *memStore) {
	t.Helper()
	for i := 0; i < 40 && rec.Status != chain.StatusConfirmed; i++ {
		if err := w.Stamp(context.Background(), cp, rec, st); err != nil {
			t.Fatalf("stamp %d (%s): %v", i, rec.Status, err)
		}
		r.commit(1)
	}
	if rec.Status != chain.StatusConfirmed {
		t.Fatalf("not confirmed: %+v", rec)
	}
}

func TestAnchorFullFlowNeedsTenConfirmations(t *testing.T) {
	r := newRig(t)
	w := r.witness(10)
	cp, rec, st := checkpoint("cp-1"), pending(), newMemStore()
	ctx := context.Background()

	if err := w.Stamp(ctx, cp, rec, st); err != nil {
		t.Fatal(err)
	}
	if rec.Status != chain.StatusSubmitted || len(rec.TxHashes) != 1 || st.saved[rec.ID].Status != chain.StatusSubmitting {
		t.Fatalf("after send: %+v (saved %s)", rec, st.saved[rec.ID].Status)
	}
	r.commit(1) // mined
	for i := 0; i < 9; i++ {
		if err := w.Stamp(ctx, cp, rec, st); err != nil {
			t.Fatal(err)
		}
		if rec.Status == chain.StatusConfirmed {
			t.Fatalf("confirmed after %d blocks on top; need 10", i)
		}
		r.commit(1)
	}
	r.commit(1)
	if err := w.Stamp(ctx, cp, rec, st); err != nil {
		t.Fatal(err)
	}
	if rec.Status != chain.StatusConfirmed || rec.ExternalRef != rec.TxHashes[0] {
		t.Fatalf("after depth: %+v", rec)
	}
	if rec.Proof["block_number"] == nil || rec.Proof["log_index"] == nil ||
		rec.Proof["submitter"] != strings.ToLower(crypto.PubkeyToAddress(r.key.PublicKey).Hex()) {
		t.Fatalf("proof = %v", rec.Proof)
	}
	at, err := w.AnchoredAt(ctx, cp.Hash, nil)
	if err != nil || at == 0 {
		t.Fatalf("anchoredAt = %d, %v", at, err)
	}
}

func TestCrashBetweenSignAndBroadcastResendsSameBytes(t *testing.T) {
	r := newRig(t)
	w := r.witness(2)
	cp, rec, st := checkpoint("cp-crash"), pending(), newMemStore()
	ctx := context.Background()
	crash := errors.New("process killed")
	w.afterSave = func() error { return crash }
	if err := w.Stamp(ctx, cp, rec, st); !errors.Is(err, crash) {
		t.Fatalf("want simulated crash, got %v", err)
	}
	saved := st.saved[rec.ID]
	if saved.Status != chain.StatusSubmitting || len(saved.RawTx) == 0 || len(saved.TxHashes) != 1 || saved.Nonce == nil {
		t.Fatalf("signed transaction must be stored before broadcast: %+v", saved)
	}
	r.commit(1)
	if at, _ := w.AnchoredAt(ctx, cp.Hash, nil); at != 0 {
		t.Fatal("nothing should be on chain: the broadcast never happened")
	}

	// Restart: a fresh witness resumes from the stored row only.
	w2 := r.witness(2)
	rec2 := saved
	drive(t, r, w2, cp, &rec2, st)
	if len(rec2.TxHashes) != 1 || rec2.ExternalRef != saved.TxHashes[0] {
		t.Fatalf("resume must broadcast the stored transaction, not a new one: %v -> %s", rec2.TxHashes, rec2.ExternalRef)
	}
	nonce, _ := r.client.NonceAt(ctx, crypto.PubkeyToAddress(r.key.PublicKey), nil)
	if nonce != 2 { // deploy + one anchor
		t.Fatalf("account sent %d transactions, want 2", nonce)
	}
}

func TestReanchorIsIdempotent(t *testing.T) {
	r := newRig(t)
	w := r.witness(2)
	cp, st := checkpoint("cp-again"), newMemStore()
	first := pending()
	drive(t, r, w, cp, first, st)
	ctx := context.Background()
	from := crypto.PubkeyToAddress(r.key.PublicKey)
	before, _ := r.client.NonceAt(ctx, from, nil)

	// Same checkpoint hash, fresh row (e.g. an operator reset): no new
	// transaction, and the original one is found and recorded.
	second := pending()
	drive(t, r, w, cp, second, st)
	after, _ := r.client.NonceAt(ctx, from, nil)
	if after != before {
		t.Fatalf("re-anchoring sent %d transaction(s)", after-before)
	}
	if second.ExternalRef != first.ExternalRef || len(second.TxHashes) != 0 {
		t.Fatalf("re-anchor must adopt the original tx %s, got %s %v", first.ExternalRef, second.ExternalRef, second.TxHashes)
	}
}

func TestStuckTransactionIsReplacedKeepingHashes(t *testing.T) {
	// The miner ignores tips under 1.5 gwei; the node suggests 1 gwei, so
	// the first transaction is stuck until the fee is bumped high enough.
	minTip := big.NewInt(1_500_000_000)
	r := newRig(t, func(o *rigOpts) { o.simOpts = append(o.simOpts, simulated.WithMinerMinTip(minTip)) })
	w := r.witness(1)
	w.b = lowTipBackend{r.client}
	w.cfg.ReplaceAfter = time.Nanosecond
	w.cfg.MaxFeePerGas = big.NewInt(500_000_000_000)
	cp, rec, st := checkpoint("cp-stuck"), pending(), newMemStore()
	drive(t, r, w, cp, rec, st)
	if len(rec.TxHashes) < 2 {
		t.Fatalf("expected replacements, hashes = %v", rec.TxHashes)
	}
	if rec.ExternalRef != rec.TxHashes[len(rec.TxHashes)-1] {
		t.Fatalf("the mined replacement must be recorded: %s not last of %v", rec.ExternalRef, rec.TxHashes)
	}
	var tx types.Transaction
	if err := tx.UnmarshalBinary(rec.RawTx); err != nil || tx.Nonce() != uint64(*rec.Nonce) || tx.GasTipCap().Cmp(minTip) < 0 {
		t.Fatalf("replacement must reuse the nonce with a higher tip: %v nonce %d tip %v", err, tx.Nonce(), tx.GasTipCap())
	}
}

func TestStoredUnsentTransactionHoldsItsNonce(t *testing.T) {
	r := newRig(t)
	w := r.witness(1)
	st := newMemStore()
	crash := errors.New("killed")
	w.afterSave = func() error { return crash }
	a := pending()
	if err := w.Stamp(context.Background(), checkpoint("a"), a, st); !errors.Is(err, crash) {
		t.Fatal(err)
	}
	w.afterSave = nil
	b := pending()
	if err := w.Stamp(context.Background(), checkpoint("b"), b, st); err != nil {
		t.Fatal(err)
	}
	if *b.Nonce != *st.saved[a.ID].Nonce+1 {
		t.Fatalf("second checkpoint reused nonce %d of a stored, unsent transaction", *b.Nonce)
	}
	// Both complete, in order.
	ra := st.saved[a.ID]
	drive(t, r, w, checkpoint("a"), &ra, st)
	drive(t, r, w, checkpoint("b"), b, st)
}

func TestRefusals(t *testing.T) {
	r := newRig(t, func(o *rigOpts) { o.otherSubmitter = true })
	w := r.witness(1)
	err := w.Stamp(context.Background(), checkpoint("x"), pending(), newMemStore())
	if !chain.IsPermanent(err) || !strings.Contains(err.Error(), "revert") {
		t.Fatalf("a key that is not the submitter must fail permanently, got %v", err)
	}
	wrong, _ := New(r.client, NewKeySignerFrom(r.key), Config{ChainID: BaseSepolia, Contract: r.contract})
	if err := wrong.Stamp(context.Background(), checkpoint("y"), pending(), newMemStore()); !chain.IsPermanent(err) {
		t.Fatalf("an RPC on another chain must be refused, got %v", err)
	}
}

func TestRecoverableSignatureLowS(t *testing.T) {
	key, _ := crypto.GenerateKey()
	digest := crypto.Keccak256([]byte("tx"))
	sig, _ := crypto.Sign(digest, key)
	r, s := new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:64])
	highS := new(big.Int).Sub(secp256k1N, s) // the other valid s, as KMS may return
	der, _ := asn1Marshal(r, highS)
	out, err := recoverable(der, digest, &key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	if new(big.Int).SetBytes(out[32:64]).Cmp(new(big.Int).Rsh(secp256k1N, 1)) > 0 {
		t.Fatal("s must be normalised to the lower half")
	}
	pub, err := crypto.SigToPub(digest, out)
	if err != nil || crypto.PubkeyToAddress(*pub) != crypto.PubkeyToAddress(key.PublicKey) {
		t.Fatalf("signature does not recover: %v", err)
	}
}

func asn1Marshal(r, s *big.Int) ([]byte, error) {
	return asn1.Marshal(struct{ R, S *big.Int }{r, s})
}

// lowTipBackend suggests a tip below what the miner accepts.
type lowTipBackend struct{ simulated.Client }

func (lowTipBackend) SuggestGasTipCap(context.Context) (*big.Int, error) {
	return big.NewInt(1_000_000_000), nil
}
