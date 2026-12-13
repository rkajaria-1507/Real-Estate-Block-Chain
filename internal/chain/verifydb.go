package chain

import (
	"bytes"
	"context"
	"crypto/sha256"
	"time"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// CheckpointCheck is the result of re-verifying every stored checkpoint.
type CheckpointCheck struct {
	Checked         int64  `json:"checked"`
	FirstBadFromSeq *int64 `json:"firstBadFromSeq"` // nil: all intact
	Reason          string `json:"reason,omitempty"`
}

// VerifyCheckpoints re-checks every checkpoint against the ledger: the body
// is canonical and hashes to checkpoint_hash, its columns match the body,
// the chain of checkpoints is contiguous, the signature verifies under the
// registered key valid at issued_at, and the Merkle root and head hash
// recompute from the entries. It runs nightly with the ledger check.
func VerifyCheckpoints(ctx context.Context, q db.DBTX) (CheckpointCheck, error) {
	var res CheckpointCheck
	rows, err := q.Query(ctx, `
		SELECT c.id, c.log_id, c.from_seq, c.to_seq, c.entry_count, c.head_hash, c.merkle_root, c.prev_checkpoint_hash,
		       c.issued_at, c.body, c.checkpoint_hash, c.signature, k.public_key_der, k.valid_from, k.valid_to
		  FROM ledger.checkpoint c JOIN ledger.signing_key k ON k.key_id = c.key_id
		 ORDER BY c.from_seq`)
	if err != nil {
		return res, err
	}
	type row struct {
		id                      uuid.UUID
		logID                   string
		from, to                int64
		count                   int
		head, root, prev        []byte
		issued                  time.Time
		body, hash, sig, keyDER []byte
		validFrom               time.Time
		validTo                 *time.Time
	}
	var all []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.id, &x.logID, &x.from, &x.to, &x.count, &x.head, &x.root, &x.prev, &x.issued, &x.body,
			&x.hash, &x.sig, &x.keyDER, &x.validFrom, &x.validTo); err != nil {
			rows.Close()
			return res, err
		}
		all = append(all, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return res, err
	}
	prevTo, prevHash := int64(0), make([]byte, 32)
	for _, x := range all {
		bad := func(reason string) (CheckpointCheck, error) {
			f := x.from
			res.FirstBadFromSeq, res.Reason = &f, reason
			return res, nil
		}
		b, err := ParseBody(x.body)
		if err != nil {
			return bad("body: " + err.Error())
		}
		sum := sha256.Sum256(x.body)
		if !bytes.Equal(sum[:], x.hash) {
			return bad("checkpoint_hash is not SHA-256 of the body")
		}
		if b.LogID != x.logID || b.FromSeq != x.from || b.ToSeq != x.to || b.EntryCount != x.count ||
			!bytes.Equal(b.HeadHash[:], x.head) || !bytes.Equal(b.MerkleRoot[:], x.root) ||
			!bytes.Equal(b.PrevCheckpointHash[:], x.prev) || !b.IssuedAt.Equal(x.issued) {
			return bad("columns do not match the signed body")
		}
		if b.FromSeq != prevTo+1 || !bytes.Equal(b.PrevCheckpointHash[:], prevHash) {
			return bad("not contiguous with the previous checkpoint")
		}
		pub, err := ParsePublicKeyDER(x.keyDER)
		if err != nil {
			return bad("signing key: " + err.Error())
		}
		if !VerifySignature(pub, sum, x.sig) {
			return bad("signature does not verify")
		}
		if b.IssuedAt.Before(x.validFrom) || (x.validTo != nil && !b.IssuedAt.Before(*x.validTo)) {
			return bad("signed outside the key's validity window")
		}
		entries, err := ledger.Range(ctx, q, b.FromSeq, b.ToSeq)
		if err != nil {
			return res, err
		}
		if len(entries) != b.EntryCount {
			return bad("ledger range does not have entry_count entries")
		}
		leaves := make([][32]byte, len(entries))
		for i, e := range entries {
			leaves[i] = e.EntryHash
		}
		if ledger.MerkleRoot(leaves) != b.MerkleRoot || leaves[len(leaves)-1] != b.HeadHash {
			return bad("Merkle root or head hash does not recompute from the ledger")
		}
		prevTo, prevHash = b.ToSeq, x.hash
		res.Checked++
	}
	return res, nil
}
