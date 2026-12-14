package chain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Witness statuses (ledger.witness.status).
const (
	StatusPending    = "pending"
	StatusSubmitting = "submitting"
	StatusSubmitted  = "submitted"
	StatusConfirmed  = "confirmed"
	StatusFailed     = "failed"
)

// Witness methods.
const (
	MethodRFC3161   = "rfc3161"
	MethodEVM       = "evm"
	MethodFabric    = "fabric"
	MethodSimulated = "simulated"
)

// Record is one ledger.witness row: the state of one witness for one
// checkpoint. Witnesses read and advance it; the worker stores it.
type Record struct {
	ID            uuid.UUID
	CheckpointID  uuid.UUID
	Method        string
	Status        string
	ExternalRef   string
	Proof         map[string]any // method-specific, public (served in proof bundles)
	Evidence      []byte         // RFC 3161: DER TimeStampResp
	RawTx         []byte         // EVM: latest signed transaction
	TxHashes      []string       // EVM: every transaction hash broadcast, oldest first
	Nonce         *int64         // EVM: nonce shared by TxHashes
	Attempts      int
	LastError     string
	NextAttemptAt time.Time
	SubmittedAt   *time.Time
	ConfirmedAt   *time.Time
}

// Store is what a witness may ask of the worker while stamping.
type Store interface {
	// Save persists r now, before an external side effect. It fails if this
	// worker no longer holds the anchoring lease, so two workers can never
	// both broadcast for the same row.
	Save(ctx context.Context, r *Record) error
	// MaxOpenNonce is the highest nonce of an unconfirmed transaction this
	// method has stored for account (nil if none). A transaction stored
	// but never broadcast (crash) is invisible to the node's pending nonce,
	// so a new one must not reuse its nonce.
	MaxOpenNonce(ctx context.Context, method, account string) (*int64, error)
}

// Witness stamps checkpoints on an external system.
//
// Stamp advances r by at most one step of the method's state machine and
// MUST be idempotent: the worker calls it again after crashes, timeouts and
// lost leases with whatever r was last saved. A witness that needs to wait
// (confirmations) leaves r unconfirmed and sets r.NextAttemptAt. The worker
// saves r after Stamp returns nil; on error it records the error and backs
// off, keeping r as last saved.
type Witness interface {
	Method() string
	Stamp(ctx context.Context, cp *Checkpoint, r *Record, st Store) error
}

// ErrConflict means a witness holds something different from our ledger,
// or the ledger does not verify. It is not retryable: either the database
// was rewritten, or someone else writes to the witness. Both need a human,
// and the worker logs it at error level with alert=true.
var ErrConflict = errors.New("chain: witness disagrees with local ledger")

// permanentError marks a failure that retrying cannot fix (a reverted
// transaction, a rotated submitter key): the row moves to 'failed' and an
// operator resets it to 'pending' after fixing the cause.
type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// Permanent wraps err so the worker marks the witness failed.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err}
}

// IsPermanent reports whether err (or ErrConflict) must not be retried.
func IsPermanent(err error) bool {
	var p permanentError
	return errors.As(err, &p) || errors.Is(err, ErrConflict)
}

// Simulated confirms every checkpoint at once. It proves nothing and is
// labelled simulated everywhere; config refuses it in production.
type Simulated struct{}

// NewSimulated returns the development witness.
func NewSimulated() *Simulated { return &Simulated{} }

// Method implements Witness.
func (Simulated) Method() string { return MethodSimulated }

// Stamp implements Witness.
func (Simulated) Stamp(_ context.Context, cp *Checkpoint, r *Record, _ Store) error {
	ref := sha256.Sum256(append([]byte("simulated:"), cp.Hash[:]...))
	now := time.Now().UTC()
	r.Status, r.ExternalRef, r.ConfirmedAt = StatusConfirmed, "sim-"+hex.EncodeToString(ref[:8]), &now
	r.Proof = map[string]any{"note": "simulated witness, development only; proves nothing"}
	return nil
}

// Redactor removes configured secrets (RPC URLs carry API keys in their
// path, and net/http errors quote the URL) from error text before it is
// logged or stored in ledger.witness.last_error.
type Redactor []string

// Redact returns err's message with every secret replaced.
func (r Redactor) Redact(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	for _, secret := range r {
		if len(secret) >= 8 {
			s = strings.ReplaceAll(s, secret, "[redacted]")
		}
	}
	return s
}

// Batch is the range form of a checkpoint used by range-based witnesses
// (the Fabric recordanchor chaincode).
type Batch struct {
	State      string
	FromSeq    int64
	ToSeq      int64
	HeadHash   [32]byte
	MerkleRoot [32]byte
	EntryCount int
}

// Receipt is a range-based witness's acknowledgement.
type Receipt struct {
	ExternalRef string
	Proof       map[string]any
}

// Anchorer is a range-based witness (Fabric). AnchorBatch MUST be
// idempotent for an identical batch.
type Anchorer interface {
	Method() string
	AnchorBatch(ctx context.Context, b Batch) (Receipt, error)
}

// AnchorerWitness adapts an Anchorer to the Witness interface. Checkpoints
// are contiguous, so the chaincode's own contiguity rule still holds.
type AnchorerWitness struct {
	A     Anchorer
	State string
}

// Method implements Witness.
func (w AnchorerWitness) Method() string { return w.A.Method() }

// Stamp implements Witness.
func (w AnchorerWitness) Stamp(ctx context.Context, cp *Checkpoint, r *Record, _ Store) error {
	b := cp.Body
	rec, err := w.A.AnchorBatch(ctx, Batch{State: w.State, FromSeq: b.FromSeq, ToSeq: b.ToSeq, HeadHash: b.HeadHash,
		MerkleRoot: b.MerkleRoot, EntryCount: b.EntryCount})
	if err != nil {
		return err
	}
	if rec.ExternalRef == "" {
		return fmt.Errorf("%s: empty receipt", w.A.Method())
	}
	now := time.Now().UTC()
	if rec.Proof == nil {
		rec.Proof = map[string]any{}
	}
	rec.Proof["checkpoint_hash"] = cp.HashHex()
	r.Status, r.ExternalRef, r.Proof, r.ConfirmedAt = StatusConfirmed, rec.ExternalRef, rec.Proof, &now
	return nil
}
