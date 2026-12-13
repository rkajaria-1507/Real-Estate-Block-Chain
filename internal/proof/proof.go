// Package proof answers "how can I check this without trusting you?": the
// ledger entry that recorded a document, its RFC 6962 inclusion path in a
// checkpoint, and the witnesses that stamped the checkpoint (ADR 0011).
//
// It is read-only and is the one place the API reads anchoring tables, so
// when the anchoring workstream replaces ledger.anchor with
// ledger.checkpoint + ledger.witness only this file changes. Until then each
// ledger.anchor row is presented as a checkpoint with a single witness.
package proof

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// Algorithm names the inclusion proof construction.
const Algorithm = "RFC 6962 Merkle tree hash over entry_hash values"

// Entry is a ledger entry as the API shows it (no actor id).
type Entry struct {
	Seq           int64     `json:"seq"`
	RecordedAt    time.Time `json:"recordedAt"`
	EntityType    string    `json:"entityType"`
	EntityID      uuid.UUID `json:"entityId"`
	Event         string    `json:"event"`
	PayloadSHA256 string    `json:"payloadSha256"`
	PrevHash      string    `json:"prevHash"`
	EntryHash     string    `json:"entryHash"`
}

// EntryOf converts a ledger entry.
func EntryOf(e ledger.Entry) Entry {
	return Entry{Seq: e.Seq, RecordedAt: e.RecordedAt, EntityType: e.EntityType, EntityID: e.EntityID, Event: e.Event,
		PayloadSHA256: hex.EncodeToString(e.PayloadSHA256[:]), PrevHash: hex.EncodeToString(e.PrevHash[:]),
		EntryHash: hex.EncodeToString(e.EntryHash[:])}
}

// Witness is one external stamp on a checkpoint.
type Witness struct {
	Method      string     `json:"method"`
	Status      string     `json:"status"`
	ExternalRef *string    `json:"externalRef"`
	ConfirmedAt *time.Time `json:"confirmedAt"`
	Simulated   bool       `json:"simulated"`
}

// Checkpoint is a batch of entries committed as one Merkle root.
type Checkpoint struct {
	ID             uuid.UUID `json:"id"`
	FromSeq        int64     `json:"fromSeq"`
	ToSeq          int64     `json:"toSeq"`
	EntryCount     int       `json:"entryCount"`
	MerkleRoot     string    `json:"merkleRoot"`
	HeadHash       string    `json:"headHash"`
	CheckpointHash *string   `json:"checkpointHash"`
	IssuedAt       time.Time `json:"issuedAt"`
	Witnesses      []Witness `json:"witnesses"`
}

// Status says whether an entry is covered by a confirmed checkpoint.
type Status struct {
	Status     string      `json:"status"` // pending | anchored
	Checkpoint *Checkpoint `json:"checkpoint"`
}

// Inclusion is an RFC 6962 audit path.
type Inclusion struct {
	LeafIndex  int      `json:"leafIndex"`
	TreeSize   int      `json:"treeSize"`
	AuditPath  []string `json:"auditPath"`
	MerkleRoot string   `json:"merkleRoot"`
	Algorithm  string   `json:"algorithm"`
}

const checkpointSelect = `SELECT id, method, from_seq, to_seq, entry_count, merkle_root, head_hash, status,
	       external_ref, created_at, confirmed_at FROM ledger.anchor`

func scanCheckpoint(r pgx.Row) (Checkpoint, error) {
	var c Checkpoint
	var w Witness
	var root, head []byte
	err := r.Scan(&c.ID, &w.Method, &c.FromSeq, &c.ToSeq, &c.EntryCount, &root, &head, &w.Status,
		&w.ExternalRef, &c.IssuedAt, &w.ConfirmedAt)
	c.MerkleRoot, c.HeadHash = hex.EncodeToString(root), hex.EncodeToString(head)
	w.Simulated = w.Method == "simulated"
	c.Witnesses = []Witness{w}
	return c, err
}

// For returns the anchoring status of entry seq.
func For(ctx context.Context, q db.DBTX, seq int64) (Status, error) {
	c, err := scanCheckpoint(q.QueryRow(ctx, checkpointSelect+`
		WHERE status = 'confirmed' AND from_seq <= $1 AND to_seq >= $1
		ORDER BY method = 'simulated', confirmed_at LIMIT 1`, seq))
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{Status: "pending"}, nil
	}
	if err != nil {
		return Status{}, err
	}
	return Status{Status: "anchored", Checkpoint: &c}, nil
}

// Prove returns the inclusion path of entry seq in its confirmed
// checkpoint, or (nil, nil) when it is not anchored yet.
func Prove(ctx context.Context, q db.DBTX, seq int64) (*Inclusion, *Checkpoint, error) {
	st, err := For(ctx, q, seq)
	if err != nil || st.Checkpoint == nil {
		return nil, nil, err
	}
	c := st.Checkpoint
	entries, err := ledger.Range(ctx, q, c.FromSeq, c.ToSeq)
	if err != nil {
		return nil, nil, err
	}
	if len(entries) != c.EntryCount {
		return nil, nil, errors.New("proof: ledger range does not match its checkpoint")
	}
	leaves := make([][32]byte, len(entries))
	for i, e := range entries {
		leaves[i] = e.EntryHash
	}
	idx := int(seq - c.FromSeq)
	if root := ledger.MerkleRoot(leaves); hex.EncodeToString(root[:]) != c.MerkleRoot {
		return nil, nil, errors.New("proof: recomputed Merkle root does not match the checkpoint")
	}
	path := ledger.MerkleProof(leaves, idx)
	hexPath := make([]string, len(path))
	for i, p := range path {
		hexPath[i] = hex.EncodeToString(p[:])
	}
	return &Inclusion{LeafIndex: idx, TreeSize: len(leaves), AuditPath: hexPath, MerkleRoot: c.MerkleRoot, Algorithm: Algorithm}, c, nil
}

// Integrity is the document integrity panel.
type Integrity struct {
	ContentSHA256 string     `json:"contentSha256"`
	LedgerEntry   *Entry     `json:"ledgerEntry"`
	Inclusion     *Inclusion `json:"inclusion"`
	Anchoring     Status     `json:"anchoring"`
}

// ForSnapshot builds the integrity panel of a stored document.
func ForSnapshot(ctx context.Context, q db.DBTX, snapshotID uuid.UUID, contentSHA256 string) (Integrity, error) {
	out := Integrity{ContentSHA256: contentSHA256, Anchoring: Status{Status: "pending"}}
	e, err := ledger.LatestFor(ctx, q, "source_snapshot", snapshotID)
	if err != nil || e == nil {
		return out, err
	}
	ev := EntryOf(*e)
	out.LedgerEntry = &ev
	inc, cp, err := Prove(ctx, q, e.Seq)
	if err != nil {
		return out, err
	}
	if cp != nil {
		out.Inclusion = inc
		out.Anchoring = Status{Status: "anchored", Checkpoint: cp}
	}
	return out, nil
}

// Checkpoints lists checkpoints newest first.
func Checkpoints(ctx context.Context, q db.DBTX, pp page.Params) (page.Page[Checkpoint], error) {
	var k struct {
		At time.Time `json:"a"`
		ID uuid.UUID `json:"i"`
	}
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Checkpoint]{}, err
	}
	rows, err := q.Query(ctx, checkpointSelect+`
		WHERE (NOT $1::boolean OR (created_at, id) < ($2, $3))
		ORDER BY created_at DESC, id DESC LIMIT $4`, has, k.At, k.ID, pp.Fetch())
	if err != nil {
		return page.Page[Checkpoint]{}, err
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Checkpoint, error) { return scanCheckpoint(r) })
	if err != nil {
		return page.Page[Checkpoint]{}, err
	}
	return page.Build(l, pp, func(c Checkpoint) any {
		return struct {
			At time.Time `json:"a"`
			ID uuid.UUID `json:"i"`
		}{c.IssuedAt, c.ID}
	}), nil
}

// Head is the ledger head with anchoring progress.
type Head struct {
	LastSeq            int64      `json:"lastSeq"`
	LastHash           string     `json:"lastHash"`
	AnchoredTo         int64      `json:"anchoredTo"`
	LastAnchoredAt     *time.Time `json:"-"`
	OldestUnanchoredAt *time.Time `json:"oldestUnanchoredAt"`
}

// GetHead reads the head and how far confirmed checkpoints reach. Ranges
// per method are contiguous (anchor_contiguous), so the highest confirmed
// to_seq means everything before it is covered by that method.
func GetHead(ctx context.Context, q db.DBTX) (Head, error) {
	var h Head
	var hash []byte
	err := q.QueryRow(ctx, `
		SELECT hd.last_seq, hd.last_hash,
		       COALESCE((SELECT max(to_seq) FROM ledger.anchor WHERE status = 'confirmed'), 0),
		       (SELECT max(confirmed_at) FROM ledger.anchor WHERE status = 'confirmed')
		  FROM ledger.head hd WHERE hd.id = 1`).Scan(&h.LastSeq, &hash, &h.AnchoredTo, &h.LastAnchoredAt)
	if err != nil {
		return h, err
	}
	h.LastHash = hex.EncodeToString(hash)
	if h.LastSeq > h.AnchoredTo {
		if err := q.QueryRow(ctx, `SELECT recorded_at FROM ledger.entry WHERE seq = $1`, h.AnchoredTo+1).
			Scan(&h.OldestUnanchoredAt); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return h, err
		}
	}
	return h, nil
}

// Entries lists ledger entries newest first.
func Entries(ctx context.Context, q db.DBTX, entityType string, entityID *uuid.UUID, pp page.Params) (page.Page[Entry], error) {
	var k struct {
		Seq int64 `json:"s"`
	}
	if _, err := pp.Decode(&k); err != nil {
		return page.Page[Entry]{}, err
	}
	if len(entityType) > 40 {
		return page.Page[Entry]{}, apperr.BadRequest("entityType is too long")
	}
	l, err := ledger.Before(ctx, q, k.Seq, entityType, entityID, pp.Fetch())
	if err != nil {
		return page.Page[Entry]{}, err
	}
	out := make([]Entry, len(l))
	for i, e := range l {
		out[i] = EntryOf(e)
	}
	return page.Build(out, pp, func(e Entry) any {
		return struct {
			Seq int64 `json:"s"`
		}{e.Seq}
	}), nil
}

// GetEntry returns one entry.
func GetEntry(ctx context.Context, q db.DBTX, seq int64) (*Entry, error) {
	e, err := ledger.Get(ctx, q, seq)
	if err != nil {
		return nil, err
	}
	if e == nil {
		return nil, apperr.NotFound("no such ledger entry")
	}
	out := EntryOf(*e)
	return &out, nil
}

// EntryProof is an entry with its inclusion proof and checkpoint.
type EntryProof struct {
	Entry      Entry       `json:"entry"`
	Inclusion  *Inclusion  `json:"inclusion"`
	Checkpoint *Checkpoint `json:"checkpoint"`
}

// ProveEntry returns entry seq with its proof; 404 until it is anchored.
func ProveEntry(ctx context.Context, q db.DBTX, seq int64) (*EntryProof, error) {
	e, err := GetEntry(ctx, q, seq)
	if err != nil {
		return nil, err
	}
	inc, cp, err := Prove(ctx, q, seq)
	if err != nil {
		return nil, err
	}
	if cp == nil {
		return nil, apperr.NotFound("entry %d is not covered by a confirmed checkpoint yet", seq).WithCode("not_anchored")
	}
	return &EntryProof{Entry: *e, Inclusion: inc, Checkpoint: cp}, nil
}
