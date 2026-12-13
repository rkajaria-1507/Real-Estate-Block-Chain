// Package evm is the public-chain witness: it calls anchor(checkpointHash)
// on the non-upgradeable CheckpointAnchor contract (contracts/) on Base
// (anchoring spec s3). Base Sepolia (84532) in development and preview, Base
// mainnet (8453) in production.
//
// Idempotency, exactly as the spec requires:
//   - anchoredAt(h) is read first; if the hash is already anchored the
//     witness records that and sends nothing.
//   - The transaction is signed and its raw bytes, hash and nonce are saved
//     (status 'submitting') BEFORE it is broadcast; a retry re-broadcasts
//     those same bytes, so a crash between signing and broadcast can never
//     produce a second, different transaction.
//   - A transaction stuck in the mempool is replaced with the same nonce and
//     a higher fee; every hash ever broadcast is kept, and whichever one is
//     mined is the one recorded.
//   - Confirmed means a receipt with status 1 and at least Confirmations
//     blocks on top; the block number and log index are recorded.
package evm

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain/evm/anchorcontract"
)

// Chain ids.
const (
	BaseMainnet  int64 = 8453
	BaseSepolia  int64 = 84532
	EthSepolia   int64 = 11155111
	SimulatedEVM int64 = 1337 // go-ethereum's simulated backend
	LocalDevnet  int64 = 31337
)

// IsTestnet reports whether chainID is a network whose coins have no value.
// Keys held in environment variables are allowed only there.
func IsTestnet(chainID int64) bool {
	switch chainID {
	case BaseSepolia, EthSepolia, SimulatedEVM, LocalDevnet:
		return true
	}
	return false
}

// Backend is the JSON-RPC surface the witness needs. *ethclient.Client and
// the simulated backend's client both satisfy it.
type Backend interface {
	ethereum.ContractCaller
	ethereum.ChainIDReader
	ethereum.BlockNumberReader
	ethereum.GasEstimator
	ethereum.TransactionSender
	ethereum.LogFilterer
	HeaderByNumber(ctx context.Context, number *big.Int) (*types.Header, error)
	SuggestGasTipCap(ctx context.Context) (*big.Int, error)
	PendingNonceAt(ctx context.Context, account common.Address) (uint64, error)
	NonceAt(ctx context.Context, account common.Address, blockNumber *big.Int) (uint64, error)
	TransactionReceipt(ctx context.Context, txHash common.Hash) (*types.Receipt, error)
}

// TxSigner signs transactions for the submitter account.
type TxSigner interface {
	Address() common.Address
	SignTx(ctx context.Context, tx *types.Transaction, chainID *big.Int) (*types.Transaction, error)
}

// Config tunes the witness.
type Config struct {
	ChainID       int64
	Contract      common.Address
	Confirmations uint64        // blocks on top of the receipt's block; at least 10 in production
	ReplaceAfter  time.Duration // re-price a transaction still unmined after this long
	MaxFeePerGas  *big.Int      // never bid more than this (wei); nil: 50 gwei
	StartBlock    uint64        // contract deployment block, lower bound for log searches
	PollInterval  time.Duration // how soon to look again while waiting for a receipt or depth; default 2s
}

// Witness anchors checkpoint hashes on the CheckpointAnchor contract.
type Witness struct {
	b   Backend
	s   TxSigner
	cfg Config
	abi *anchorcontract.CheckpointAnchor
	now func() time.Time

	chainChecked bool
	// afterSave, if set, runs between persisting a signed transaction and
	// broadcasting it. Tests use it to simulate a crash at that point.
	afterSave func() error
}

// New builds the witness.
func New(b Backend, s TxSigner, cfg Config) (*Witness, error) {
	if cfg.Contract == (common.Address{}) {
		return nil, errors.New("evm: contract address is required")
	}
	if cfg.ChainID <= 0 {
		return nil, errors.New("evm: chain id is required")
	}
	if cfg.Confirmations == 0 {
		cfg.Confirmations = 10
	}
	if cfg.ReplaceAfter <= 0 {
		cfg.ReplaceAfter = 3 * time.Minute
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 2 * time.Second
	}
	if cfg.MaxFeePerGas == nil {
		cfg.MaxFeePerGas = big.NewInt(50_000_000_000)
	}
	return &Witness{b: b, s: s, cfg: cfg, abi: anchorcontract.NewCheckpointAnchor(), now: time.Now}, nil
}

// Method implements chain.Witness.
func (w *Witness) Method() string { return chain.MethodEVM }

// Submitter is the account that sends anchor transactions.
func (w *Witness) Submitter() common.Address { return w.s.Address() }

// ChainID is the configured chain.
func (w *Witness) ChainID() int64 { return w.cfg.ChainID }

// Contract is the CheckpointAnchor address.
func (w *Witness) Contract() common.Address { return w.cfg.Contract }

// Stamp implements chain.Witness: one step of pending -> submitting ->
// submitted -> confirmed.
func (w *Witness) Stamp(ctx context.Context, cp *chain.Checkpoint, r *chain.Record, st chain.Store) error {
	if !w.chainChecked {
		id, err := w.b.ChainID(ctx)
		if err != nil {
			return fmt.Errorf("evm: chain id: %w", err)
		}
		if id.Int64() != w.cfg.ChainID {
			// Wrong RPC endpoint: never sign for one chain and send to another.
			return chain.Permanent(fmt.Errorf("evm: RPC serves chain %d, configured for %d", id.Int64(), w.cfg.ChainID))
		}
		w.chainChecked = true
	}
	switch r.Status {
	case chain.StatusPending:
		at, err := w.AnchoredAt(ctx, cp.Hash, nil)
		if err != nil {
			return err
		}
		if at != 0 {
			return w.adoptExisting(ctx, cp, r)
		}
		return w.sendNew(ctx, cp, r, st)
	case chain.StatusSubmitting:
		if err := w.broadcast(ctx, r.RawTx); err != nil {
			return err
		}
		w.markSubmitted(r)
		return nil
	case chain.StatusSubmitted:
		return w.poll(ctx, cp, r, st)
	}
	return fmt.Errorf("evm: unexpected status %q", r.Status)
}

// AnchoredAt reads anchoredAt(h) at block (nil: latest).
func (w *Witness) AnchoredAt(ctx context.Context, h [32]byte, block *big.Int) (uint64, error) {
	return AnchoredAt(ctx, w.b, w.cfg.Contract, h, block)
}

// AnchoredAt reads anchoredAt(h) from a CheckpointAnchor contract.
func AnchoredAt(ctx context.Context, b ethereum.ContractCaller, contract common.Address, h [32]byte, block *big.Int) (uint64, error) {
	abi := anchorcontract.NewCheckpointAnchor()
	out, err := b.CallContract(ctx, ethereum.CallMsg{To: &contract, Data: abi.PackAnchoredAt(h)}, block)
	if err != nil {
		return 0, fmt.Errorf("evm: anchoredAt: %w", err)
	}
	return abi.UnpackAnchoredAt(out)
}

func (w *Witness) baseProof(r *chain.Record) {
	if r.Proof == nil {
		r.Proof = map[string]any{}
	}
	r.Proof["chain_id"] = w.cfg.ChainID
	r.Proof["contract"] = strings.ToLower(w.cfg.Contract.Hex())
	r.Proof["from"] = strings.ToLower(w.s.Address().Hex())
}

func (w *Witness) sendNew(ctx context.Context, cp *chain.Checkpoint, r *chain.Record, st chain.Store) error {
	from := w.s.Address()
	w.baseProof(r)
	nonce, err := w.b.PendingNonceAt(ctx, from)
	if err != nil {
		return fmt.Errorf("evm: nonce: %w", err)
	}
	open, err := st.MaxOpenNonce(ctx, chain.MethodEVM, strings.ToLower(from.Hex()))
	if err != nil {
		return err
	}
	if open != nil && uint64(*open)+1 > nonce {
		nonce = uint64(*open) + 1 // a stored, not yet broadcast transaction holds the lower nonce
	}
	data := w.abi.PackAnchor(cp.Hash)
	gas, err := w.b.EstimateGas(ctx, ethereum.CallMsg{From: from, To: &w.cfg.Contract, Data: data})
	if err != nil {
		if isRevert(err) {
			// "not submitter": the contract's submitter was rotated away from
			// this key. Retrying cannot help.
			return chain.Permanent(fmt.Errorf("evm: anchor would revert: %w", err))
		}
		return fmt.Errorf("evm: estimate gas: %w", err)
	}
	tip, feeCap, err := w.fees(ctx, nil)
	if err != nil {
		return err
	}
	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID: big.NewInt(w.cfg.ChainID), Nonce: nonce, GasTipCap: tip, GasFeeCap: feeCap,
		Gas: gas + gas/4, To: &w.cfg.Contract, Data: data,
	})
	return w.signSaveSend(ctx, r, st, tx)
}

// signSaveSend is the crash-safe core: sign, persist, then broadcast.
func (w *Witness) signSaveSend(ctx context.Context, r *chain.Record, st chain.Store, tx *types.Transaction) error {
	signed, err := w.s.SignTx(ctx, tx, big.NewInt(w.cfg.ChainID))
	if err != nil {
		return fmt.Errorf("evm: sign: %w", err)
	}
	raw, err := signed.MarshalBinary()
	if err != nil {
		return err
	}
	n := int64(signed.Nonce()) //nolint:gosec // nonces are far below 2^63
	r.Status, r.RawTx, r.Nonce = chain.StatusSubmitting, raw, &n
	r.TxHashes = append(r.TxHashes, signed.Hash().Hex())
	if err := st.Save(ctx, r); err != nil {
		return err // nothing was broadcast
	}
	if w.afterSave != nil {
		if err := w.afterSave(); err != nil {
			return err
		}
	}
	if err := w.broadcast(ctx, raw); err != nil {
		return err // stays 'submitting'; the retry re-broadcasts the same bytes
	}
	w.markSubmitted(r)
	return nil
}

func (w *Witness) markSubmitted(r *chain.Record) {
	now := w.now().UTC()
	r.Status, r.SubmittedAt = chain.StatusSubmitted, &now
	r.NextAttemptAt = now.Add(w.cfg.PollInterval)
}

// broadcast sends raw bytes. "Already known" and "nonce too low" mean the
// node has seen this transaction or one with its nonce was mined; polling
// sorts out which, so neither is an error here.
func (w *Witness) broadcast(ctx context.Context, raw []byte) error {
	var tx types.Transaction
	if err := tx.UnmarshalBinary(raw); err != nil {
		return chain.Permanent(fmt.Errorf("evm: stored transaction does not decode: %w", err))
	}
	err := w.b.SendTransaction(ctx, &tx)
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	for _, benign := range []string{"already known", "known transaction", "nonce too low", "already imported"} {
		if strings.Contains(msg, benign) {
			return nil
		}
	}
	return fmt.Errorf("evm: broadcast: %w", err)
}

func (w *Witness) poll(ctx context.Context, cp *chain.Checkpoint, r *chain.Record, st chain.Store) error {
	head, err := w.b.BlockNumber(ctx)
	if err != nil {
		return fmt.Errorf("evm: block number: %w", err)
	}
	for i := len(r.TxHashes) - 1; i >= 0; i-- {
		rc, err := w.b.TransactionReceipt(ctx, common.HexToHash(r.TxHashes[i]))
		if errors.Is(err, ethereum.NotFound) {
			continue
		}
		if err != nil {
			return fmt.Errorf("evm: receipt: %w", err)
		}
		if rc.Status != types.ReceiptStatusSuccessful {
			return chain.Permanent(fmt.Errorf("evm: transaction %s reverted", r.TxHashes[i]))
		}
		bn := rc.BlockNumber.Uint64()
		if head < bn+w.cfg.Confirmations {
			r.NextAttemptAt = w.now().UTC().Add(w.cfg.PollInterval)
			return nil // wait for depth
		}
		ev := w.findAnchored(rc.Logs, cp.Hash)
		if ev == nil {
			// Mined but emitted nothing: anchoredAt was already set by an
			// earlier transaction (the contract returns early).
			return w.adoptExisting(ctx, cp, r)
		}
		w.confirm(r, ev, rc.TxHash, bn)
		return nil
	}
	// No receipt for any of our transactions yet.
	from := w.s.Address()
	mined, err := w.b.NonceAt(ctx, from, nil)
	if err != nil {
		return fmt.Errorf("evm: nonce: %w", err)
	}
	if r.Nonce != nil && mined > uint64(*r.Nonce) {
		// Our nonce is used, but by none of our transactions (or the node
		// has not indexed the receipt yet). If the hash is anchored, find
		// out how; otherwise the nonce went elsewhere and we send anew.
		at, err := w.AnchoredAt(ctx, cp.Hash, nil)
		if err != nil {
			return err
		}
		if at != 0 {
			return w.adoptExisting(ctx, cp, r)
		}
		r.Status = chain.StatusPending
		return w.sendNew(ctx, cp, r, st)
	}
	if r.SubmittedAt != nil && w.now().Sub(*r.SubmittedAt) >= w.cfg.ReplaceAfter {
		return w.replace(ctx, r, st)
	}
	// Re-broadcast in case the node dropped it from its mempool.
	if err := w.broadcast(ctx, r.RawTx); err != nil {
		return err
	}
	r.NextAttemptAt = w.now().UTC().Add(w.cfg.PollInterval)
	return nil
}

// replace re-prices a stuck transaction: same nonce, same call, higher fees.
func (w *Witness) replace(ctx context.Context, r *chain.Record, st chain.Store) error {
	var old types.Transaction
	if err := old.UnmarshalBinary(r.RawTx); err != nil {
		return chain.Permanent(fmt.Errorf("evm: stored transaction does not decode: %w", err))
	}
	tip, feeCap, err := w.fees(ctx, &old)
	if err != nil {
		return err
	}
	if feeCap.Cmp(old.GasFeeCap()) <= 0 {
		// Already at the fee ceiling: keep waiting rather than overpay.
		if err := w.broadcast(ctx, r.RawTx); err != nil {
			return err
		}
		r.NextAttemptAt = w.now().UTC().Add(w.cfg.ReplaceAfter)
		return nil
	}
	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID: big.NewInt(w.cfg.ChainID), Nonce: old.Nonce(), GasTipCap: tip, GasFeeCap: feeCap,
		Gas: old.Gas(), To: old.To(), Data: old.Data(),
	})
	return w.signSaveSend(ctx, r, st, tx)
}

// fees returns EIP-1559 fees: the node's suggested tip and twice the base
// fee on top; for a replacement, at least 25% over the old ones (nodes
// require 10%). Both are capped at MaxFeePerGas.
func (w *Witness) fees(ctx context.Context, old *types.Transaction) (tip, feeCap *big.Int, err error) {
	tip, err = w.b.SuggestGasTipCap(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("evm: tip: %w", err)
	}
	h, err := w.b.HeaderByNumber(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("evm: head: %w", err)
	}
	base := h.BaseFee
	if base == nil {
		base = big.NewInt(0)
	}
	feeCap = new(big.Int).Add(new(big.Int).Mul(base, big.NewInt(2)), tip)
	if old != nil {
		bump := func(x *big.Int) *big.Int {
			return new(big.Int).Add(new(big.Int).Div(new(big.Int).Mul(x, big.NewInt(5)), big.NewInt(4)), big.NewInt(1))
		}
		tip = bigMax(tip, bump(old.GasTipCap()))
		feeCap = bigMax(feeCap, bump(old.GasFeeCap()))
	}
	if feeCap.Cmp(w.cfg.MaxFeePerGas) > 0 {
		feeCap = new(big.Int).Set(w.cfg.MaxFeePerGas)
	}
	if tip.Cmp(feeCap) > 0 {
		tip = new(big.Int).Set(feeCap)
	}
	return tip, feeCap, nil
}

// adoptExisting records an anchor made by a transaction we did not see
// mined: a receipt that is not indexed yet, or a transaction from another
// holder of the submitter key. It looks for the Anchored event; if the
// node cannot search that far back, the anchoredAt value read at a block
// Confirmations deep is the evidence.
func (w *Witness) adoptExisting(ctx context.Context, cp *chain.Checkpoint, r *chain.Record) error {
	w.baseProof(r)
	head, err := w.b.BlockNumber(ctx)
	if err != nil {
		return fmt.Errorf("evm: block number: %w", err)
	}
	logs, ferr := w.b.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(w.cfg.StartBlock), Addresses: []common.Address{w.cfg.Contract},
		Topics: [][]common.Hash{{w.abi.GetABI().Events["Anchored"].ID}, {common.Hash(cp.Hash)}},
	})
	if ferr == nil {
		for i := range logs {
			l := logs[i]
			if l.Removed {
				continue
			}
			ev, err := w.abi.UnpackAnchoredEvent(&l)
			if err != nil {
				continue
			}
			if head < l.BlockNumber+w.cfg.Confirmations {
				r.Status = chain.StatusSubmitted
				if r.SubmittedAt == nil {
					now := w.now().UTC()
					r.SubmittedAt = &now
				}
				r.NextAttemptAt = w.now().UTC().Add(w.cfg.PollInterval)
				return nil
			}
			w.confirm(r, &anchored{ev: ev, logIndex: l.Index}, l.TxHash, l.BlockNumber)
			return nil
		}
	}
	if head < w.cfg.Confirmations {
		return errors.New("evm: chain is shorter than the confirmation depth")
	}
	deep := new(big.Int).SetUint64(head - w.cfg.Confirmations)
	at, err := w.AnchoredAt(ctx, cp.Hash, deep)
	if err != nil {
		return err
	}
	if at == 0 {
		r.NextAttemptAt = w.now().UTC().Add(w.cfg.PollInterval)
		if r.Status == chain.StatusPending {
			r.Status = chain.StatusSubmitted // anchored, not yet deep enough
			now := w.now().UTC()
			r.SubmittedAt = &now
		}
		return nil
	}
	now := w.now().UTC()
	r.Status, r.ConfirmedAt = chain.StatusConfirmed, &now
	r.ExternalRef = fmt.Sprintf("anchoredAt:%d", at)
	r.Proof["anchored_at"] = at
	r.Proof["note"] = "anchored by a transaction this worker did not record; the Anchored event was not found by log search"
	return nil
}

type anchored struct {
	ev       *anchorcontract.CheckpointAnchorAnchored
	logIndex uint
}

func (w *Witness) findAnchored(logs []*types.Log, h [32]byte) *anchored {
	for _, l := range logs {
		if l.Address != w.cfg.Contract {
			continue
		}
		ev, err := w.abi.UnpackAnchoredEvent(l)
		if err == nil && ev.CheckpointHash == h {
			return &anchored{ev: ev, logIndex: l.Index}
		}
	}
	return nil
}

func (w *Witness) confirm(r *chain.Record, a *anchored, tx common.Hash, block uint64) {
	w.baseProof(r)
	now := w.now().UTC()
	r.Status, r.ConfirmedAt, r.ExternalRef = chain.StatusConfirmed, &now, tx.Hex()
	r.Proof["tx_hash"] = tx.Hex()
	r.Proof["block_number"] = block
	r.Proof["log_index"] = a.logIndex
	r.Proof["anchored_at"] = a.ev.At
	r.Proof["submitter"] = strings.ToLower(a.ev.Submitter.Hex())
	r.Proof["confirmations"] = w.cfg.Confirmations
}

func isRevert(err error) bool {
	return strings.Contains(strings.ToLower(err.Error()), "revert")
}

func bigMax(a, b *big.Int) *big.Int {
	if a.Cmp(b) >= 0 {
		return a
	}
	return b
}
