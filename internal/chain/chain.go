// Package chain anchors batches of the Postgres hash chain on an external
// witness (doc 03 s2). Fabric is optional: the platform works with the hash
// chain alone, and the anchor adds a witness we cannot rewrite on our own.
package chain

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sync"
)

// Batch fingerprints ledger entries FromSeq..ToSeq.
type Batch struct {
	State      string
	FromSeq    int64
	ToSeq      int64
	HeadHash   [32]byte // entry_hash at ToSeq
	MerkleRoot [32]byte // RFC 6962 root over entry_hash[FromSeq..ToSeq]
	EntryCount int
}

// Receipt is the witness's acknowledgement.
type Receipt struct {
	ExternalRef string         // e.g. Fabric transaction id
	Proof       map[string]any // stored as JSON on ledger.anchor
}

// Anchorer is an external witness.
//
// AnchorBatch MUST be idempotent for an identical batch: the worker retries
// after crashes and timeouts, and a retry of a batch that did commit must
// succeed (returning the original receipt), not fail or double-record.
type Anchorer interface {
	Method() string
	AnchorBatch(ctx context.Context, b Batch) (Receipt, error)
}

// ErrConflict means the witness holds a DIFFERENT batch for this range, or
// its head is not where we expect. It is not retryable: either our database
// was rewritten after anchoring, or someone else is writing to the channel.
// Both need a human.
var ErrConflict = errors.New("chain: witness disagrees with local ledger")

// Simulated is a stand-in witness for development and demos. It performs the
// same validation as the chaincode in memory and returns a deterministic
// reference. It proves nothing and the UI labels it as simulated; config
// refuses it in production.
type Simulated struct {
	mu      sync.Mutex
	batches map[int64]Batch
	lastTo  int64
}

// NewSimulated returns an empty simulated witness. State is per process: on
// restart it accepts the next batch after whatever the database last
// confirmed (see Worker.resume).
func NewSimulated() *Simulated { return &Simulated{batches: map[int64]Batch{}} }

// Method implements Anchorer.
func (s *Simulated) Method() string { return "simulated" }

// AnchorBatch implements Anchorer.
func (s *Simulated) AnchorBatch(_ context.Context, b Batch) (Receipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.batches[b.FromSeq]; ok {
		if prev != b {
			return Receipt{}, ErrConflict
		}
		return receiptFor(b), nil
	}
	if s.lastTo != 0 && b.FromSeq != s.lastTo+1 {
		return Receipt{}, ErrConflict
	}
	s.batches[b.FromSeq] = b
	s.lastTo = b.ToSeq
	return receiptFor(b), nil
}

func receiptFor(b Batch) Receipt {
	h := sha256.Sum256(append(b.HeadHash[:], b.MerkleRoot[:]...))
	return Receipt{
		ExternalRef: "sim-" + hex.EncodeToString(h[:8]),
		Proof:       map[string]any{"note": "simulated witness, development only"},
	}
}
