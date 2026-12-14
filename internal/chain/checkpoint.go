// Package chain turns the Postgres hash chain into signed checkpoints and has
// external witnesses stamp them (ADR 0011, ADR 0012, anchoring spec s2).
//
// A checkpoint is method-independent: one RFC 8785 canonical JSON body per
// batch of ledger entries, hashed (checkpoint_hash) and signed with ECDSA
// P-256. Every witness (RFC 3161 TSA, the CheckpointAnchor contract on Base,
// optionally Fabric) stamps that same hash, so one proof bundle carries one
// checkpoint and every witness of it.
package chain

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/jcs"
)

// BodyVersion is the checkpoint body format version ("v").
const BodyVersion = 1

// Alg is the only checkpoint signature algorithm: ECDSA P-256 with SHA-256,
// ASN.1 DER signature (JOSE name ES256).
const Alg = "ES256"

var logIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]{0,99}$`)

// ValidLogID reports whether s is an acceptable log id ("wb-records/prod").
func ValidLogID(s string) bool { return logIDPattern.MatchString(s) }

// Body is the signed content of a checkpoint (anchoring spec s2).
type Body struct {
	LogID              string
	FromSeq            int64
	ToSeq              int64
	HeadHash           [32]byte // entry_hash at ToSeq
	MerkleRoot         [32]byte // RFC 6962 root over entry_hash[FromSeq..ToSeq]
	EntryCount         int
	PrevCheckpointHash [32]byte // zero for the first checkpoint
	IssuedAt           time.Time
}

// Canonical returns the RFC 8785 bytes that are hashed and signed.
func (b Body) Canonical() ([]byte, error) {
	if !ValidLogID(b.LogID) {
		return nil, fmt.Errorf("checkpoint: invalid log id %q", b.LogID)
	}
	if b.FromSeq < 1 || b.ToSeq < b.FromSeq || int64(b.EntryCount) != b.ToSeq-b.FromSeq+1 {
		return nil, fmt.Errorf("checkpoint: invalid range %d..%d (%d entries)", b.FromSeq, b.ToSeq, b.EntryCount)
	}
	return jcs.Marshal(map[string]any{
		"v":                    BodyVersion,
		"log_id":               b.LogID,
		"from_seq":             b.FromSeq,
		"to_seq":               b.ToSeq,
		"head_hash":            hex.EncodeToString(b.HeadHash[:]),
		"merkle_root":          hex.EncodeToString(b.MerkleRoot[:]),
		"entry_count":          b.EntryCount,
		"prev_checkpoint_hash": hex.EncodeToString(b.PrevCheckpointHash[:]),
		"issued_at":            b.IssuedAt.UTC().Format(time.RFC3339),
	})
}

// ParseBody decodes canonical checkpoint bytes. It is strict: the input must
// be exactly the canonical form of the body it describes, so two different
// byte strings can never stand for the same checkpoint.
func ParseBody(raw []byte) (Body, error) {
	v, err := jcs.Parse(raw)
	if err != nil {
		return Body{}, err
	}
	m, ok := v.(map[string]any)
	if !ok || len(m) != 9 {
		return Body{}, errors.New("checkpoint body: expected an object with 9 members")
	}
	var b Body
	var perr error
	str := func(k string) string {
		s, ok := m[k].(string)
		if !ok && perr == nil {
			perr = fmt.Errorf("checkpoint body: %s must be a string", k)
		}
		return s
	}
	num := func(k string) int64 {
		n, ok := m[k].(interface{ Int64() (int64, error) })
		if !ok {
			if perr == nil {
				perr = fmt.Errorf("checkpoint body: %s must be an integer", k)
			}
			return 0
		}
		x, err := n.Int64()
		if err != nil && perr == nil {
			perr = fmt.Errorf("checkpoint body: %s: %w", k, err)
		}
		return x
	}
	h32 := func(k string) [32]byte {
		var out [32]byte
		d, err := hex.DecodeString(str(k))
		if (err != nil || len(d) != 32) && perr == nil {
			perr = fmt.Errorf("checkpoint body: %s must be 64 hex characters", k)
		}
		copy(out[:], d)
		return out
	}
	if num("v") != BodyVersion {
		return Body{}, fmt.Errorf("checkpoint body: unsupported version")
	}
	b.LogID = str("log_id")
	b.FromSeq, b.ToSeq, b.EntryCount = num("from_seq"), num("to_seq"), int(num("entry_count"))
	b.HeadHash, b.MerkleRoot, b.PrevCheckpointHash = h32("head_hash"), h32("merkle_root"), h32("prev_checkpoint_hash")
	b.IssuedAt, err = time.Parse(time.RFC3339, str("issued_at"))
	if perr != nil {
		return Body{}, perr
	}
	if err != nil {
		return Body{}, fmt.Errorf("checkpoint body: issued_at: %w", err)
	}
	again, err := b.Canonical()
	if err != nil {
		return Body{}, err
	}
	if !bytes.Equal(again, raw) {
		return Body{}, errors.New("checkpoint body is not in canonical form")
	}
	return b, nil
}

// Checkpoint is a signed body.
type Checkpoint struct {
	ID        uuid.UUID
	Body      Body
	Raw       []byte   // canonical body bytes
	Hash      [32]byte // SHA-256(Raw)
	Signature []byte   // ASN.1 DER ECDSA signature over Hash
	KeyID     string
	IssuedAt  time.Time
}

// HashHex is the checkpoint hash in lowercase hex.
func (c *Checkpoint) HashHex() string { return hex.EncodeToString(c.Hash[:]) }

// Signer signs checkpoint hashes with an ECDSA P-256 key.
type Signer interface {
	// KeyID names the key in /.well-known/ledger-keys.json.
	KeyID() string
	// Public returns the verification key.
	Public() *ecdsa.PublicKey
	// SignDigest returns an ASN.1 DER ECDSA signature over a SHA-256 digest.
	SignDigest(ctx context.Context, digest [32]byte) ([]byte, error)
}

// Sign builds and signs a checkpoint. It verifies its own signature before
// returning, so a misconfigured key (for example a KMS key of the wrong
// curve) fails here instead of producing proofs nobody can check.
func Sign(ctx context.Context, s Signer, b Body) (*Checkpoint, error) {
	raw, err := b.Canonical()
	if err != nil {
		return nil, err
	}
	h := sha256.Sum256(raw)
	sig, err := s.SignDigest(ctx, h)
	if err != nil {
		return nil, fmt.Errorf("sign checkpoint: %w", err)
	}
	if !VerifySignature(s.Public(), h, sig) {
		return nil, errors.New("sign checkpoint: signer returned a signature that does not verify under its public key")
	}
	return &Checkpoint{Body: b, Raw: raw, Hash: h, Signature: sig, KeyID: s.KeyID(), IssuedAt: b.IssuedAt}, nil
}

// VerifySignature checks an ES256 (DER) signature over a checkpoint hash.
func VerifySignature(pub *ecdsa.PublicKey, hash [32]byte, sig []byte) bool {
	if pub == nil {
		return false
	}
	return ecdsa.VerifyASN1(pub, hash[:], sig)
}
