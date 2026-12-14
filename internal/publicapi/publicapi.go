// Package publicapi answers the two questions anyone may ask without an
// account: "was a document with exactly these bytes recorded, and when?"
// and "what is the ledger head?". Neither answer carries personal data,
// titles, property details or who holds a document.
package publicapi

import (
	"context"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/proof"
)

var sha256Hex = regexp.MustCompile(`^[0-9a-f]{64}$`)

// CheckResult is the answer to a fingerprint check.
type CheckResult struct {
	SHA256          string     `json:"sha256"`
	Found           bool       `json:"found"`
	FirstRecordedAt *time.Time `json:"firstRecordedAt"`
	EntrySeq        *int64     `json:"entrySeq"`
	Anchoring       *Anchoring `json:"anchoring"`
}

// Anchoring is the public view of a checkpoint: its hash and the witness
// references anyone can look up (a Base transaction, a TSA serial). Unlike
// the staff view it omits the Merkle root and head hash: entry and leaf
// hashes are never published (anchoring spec s5, privacy).
type Anchoring struct {
	Status     string            `json:"status"` // pending | anchored
	Checkpoint *PublicCheckpoint `json:"checkpoint"`
}

// PublicCheckpoint identifies a signed checkpoint.
type PublicCheckpoint struct {
	CheckpointHash string          `json:"checkpointHash"`
	KeyID          string          `json:"keyId"`
	IssuedAt       time.Time       `json:"issuedAt"`
	Witnesses      []proof.Witness `json:"witnesses"`
}

// Check looks up the earliest ledger entry that recorded a stored document
// with this SHA-256. The caller hashes the file locally; the bytes never
// reach the server.
func Check(ctx context.Context, q db.DBTX, sum string) (CheckResult, error) {
	sum = strings.ToLower(strings.TrimSpace(sum))
	if !sha256Hex.MatchString(sum) {
		return CheckResult{}, apperr.Fields(apperr.FieldError{Field: "sha256", Message: "give the SHA-256 as 64 hexadecimal characters"})
	}
	raw, _ := hex.DecodeString(sum)
	out := CheckResult{SHA256: sum}
	var seq int64
	var at time.Time
	err := q.QueryRow(ctx, `
		SELECT e.seq, e.recorded_at
		  FROM registry.source_snapshot s
		  JOIN ledger.entry e ON e.entity_type = 'source_snapshot' AND e.entity_id = s.id
		 WHERE s.content_sha256 = $1
		 ORDER BY e.seq LIMIT 1`, raw).Scan(&seq, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	st, err := proof.For(ctx, q, seq)
	if err != nil {
		return out, err
	}
	pub := &Anchoring{Status: st.Status}
	if c := st.Checkpoint; c != nil {
		pub.Checkpoint = &PublicCheckpoint{CheckpointHash: c.CheckpointHash, KeyID: c.KeyID, IssuedAt: c.IssuedAt, Witnesses: c.Witnesses}
	}
	out.Found, out.FirstRecordedAt, out.EntrySeq, out.Anchoring = true, &at, &seq, pub
	return out, nil
}

// Head is the public ledger head.
type Head struct {
	Seq             int64      `json:"seq"`
	HeadHash        string     `json:"headHash"`
	LastAnchoredSeq *int64     `json:"lastAnchoredSeq"`
	LastAnchoredAt  *time.Time `json:"lastAnchoredAt"`
}

// LedgerHead returns the head and how far confirmed checkpoints reach.
func LedgerHead(ctx context.Context, q db.DBTX) (Head, error) {
	h, err := proof.GetHead(ctx, q)
	if err != nil {
		return Head{}, err
	}
	out := Head{Seq: h.LastSeq, HeadHash: h.LastHash, LastAnchoredAt: h.LastAnchoredAt}
	if h.AnchoredTo > 0 {
		v := h.AnchoredTo
		out.LastAnchoredSeq = &v
	}
	return out, nil
}
