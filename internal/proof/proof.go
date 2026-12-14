// Package proof answers "how can I check this without trusting you?": the
// ledger entry that recorded a document, its RFC 6962 inclusion path in a
// signed checkpoint, and the witnesses that stamped the checkpoint (ADR
// 0011, ADR 0012). It builds the portable proof bundle of anchoring spec
// s5 and verifies one offline (verify.go), and publishes the checkpoint
// signing keys (keys.go).
//
// It is read-only: the chain package writes checkpoints and witnesses.
package proof

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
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
	Method      string         `json:"method"`
	Status      string         `json:"status"`
	ExternalRef *string        `json:"externalRef"`
	ConfirmedAt *time.Time     `json:"confirmedAt"`
	Simulated   bool           `json:"simulated"`
	Details     map[string]any `json:"details"` // public, method-specific: tx hash and block, TSA name and genTime
}

// Checkpoint is a signed batch of entries committed as one Merkle root.
type Checkpoint struct {
	ID                 uuid.UUID `json:"id"`
	LogID              string    `json:"logId"`
	FromSeq            int64     `json:"fromSeq"`
	ToSeq              int64     `json:"toSeq"`
	EntryCount         int       `json:"entryCount"`
	MerkleRoot         string    `json:"merkleRoot"`
	HeadHash           string    `json:"headHash"`
	CheckpointHash     string    `json:"checkpointHash"`
	PrevCheckpointHash string    `json:"prevCheckpointHash"`
	KeyID              string    `json:"keyId"`
	Signature          string    `json:"signature"` // base64 DER ECDSA P-256
	IssuedAt           time.Time `json:"issuedAt"`
	Witnesses          []Witness `json:"witnesses"`
}

// anchored: at least one witness has confirmed the checkpoint.
func (c *Checkpoint) anchored() bool {
	for _, w := range c.Witnesses {
		if w.Status == chain.StatusConfirmed {
			return true
		}
	}
	return false
}

// Status says whether an entry is covered by a witnessed checkpoint.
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

func checkpointOf(cp *chain.Checkpoint, ws []*chain.Record) Checkpoint {
	b := cp.Body
	out := Checkpoint{ID: cp.ID, LogID: b.LogID, FromSeq: b.FromSeq, ToSeq: b.ToSeq, EntryCount: b.EntryCount,
		MerkleRoot: hex.EncodeToString(b.MerkleRoot[:]), HeadHash: hex.EncodeToString(b.HeadHash[:]),
		CheckpointHash: cp.HashHex(), PrevCheckpointHash: hex.EncodeToString(b.PrevCheckpointHash[:]),
		KeyID: cp.KeyID, Signature: base64.StdEncoding.EncodeToString(cp.Signature), IssuedAt: b.IssuedAt,
		Witnesses: make([]Witness, 0, len(ws))}
	for _, r := range ws {
		w := Witness{Method: r.Method, Status: r.Status, ConfirmedAt: r.ConfirmedAt, Simulated: r.Method == chain.MethodSimulated,
			Details: publicDetails(r.Proof)}
		if r.ExternalRef != "" {
			ref := r.ExternalRef
			w.ExternalRef = &ref
		}
		out.Witnesses = append(out.Witnesses, w)
	}
	return out
}

// publicDetails keeps the witness proof fields that are safe to show.
func publicDetails(p map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range []string{"chain_id", "contract", "tx_hash", "block_number", "log_index", "submitter", "anchored_at",
		"tsa", "gen_time", "serial", "policy", "chain_checked", "note"} {
		if v, ok := p[k]; ok {
			out[k] = v
		}
	}
	return out
}

func loadCheckpoint(ctx context.Context, q db.DBTX, seq int64) (*chain.Checkpoint, *Checkpoint, error) {
	cp, err := chain.CheckpointCovering(ctx, q, seq)
	if err != nil || cp == nil {
		return nil, nil, err
	}
	ws, err := chain.WitnessesOf(ctx, q, cp.ID)
	if err != nil {
		return nil, nil, err
	}
	view := checkpointOf(cp, ws)
	return cp, &view, nil
}

// For returns the anchoring status of entry seq: anchored once a checkpoint
// covering it has at least one confirmed witness.
func For(ctx context.Context, q db.DBTX, seq int64) (Status, error) {
	_, c, err := loadCheckpoint(ctx, q, seq)
	if err != nil {
		return Status{}, err
	}
	if c == nil || !c.anchored() {
		return Status{Status: "pending", Checkpoint: c}, nil
	}
	return Status{Status: "anchored", Checkpoint: c}, nil
}

// Prove returns the inclusion path of entry seq in its witnessed
// checkpoint, or (nil, nil) when it is not anchored yet.
func Prove(ctx context.Context, q db.DBTX, seq int64) (*Inclusion, *Checkpoint, error) {
	cp, c, err := loadCheckpoint(ctx, q, seq)
	if err != nil || c == nil || !c.anchored() {
		return nil, nil, err
	}
	leaves, err := leavesOf(ctx, q, cp)
	if err != nil {
		return nil, nil, err
	}
	idx := int(seq - cp.Body.FromSeq)
	path := ledger.MerkleProof(leaves, idx)
	hexPath := make([]string, len(path))
	for i, p := range path {
		hexPath[i] = hex.EncodeToString(p[:])
	}
	return &Inclusion{LeafIndex: idx, TreeSize: len(leaves), AuditPath: hexPath, MerkleRoot: c.MerkleRoot, Algorithm: Algorithm}, c, nil
}

// leavesOf reads the entry hashes of a checkpoint and checks them against
// its Merkle root, so a proof is never built over a rewritten range.
func leavesOf(ctx context.Context, q db.DBTX, cp *chain.Checkpoint) ([][32]byte, error) {
	entries, err := ledger.Range(ctx, q, cp.Body.FromSeq, cp.Body.ToSeq)
	if err != nil {
		return nil, err
	}
	if len(entries) != cp.Body.EntryCount {
		return nil, errors.New("proof: ledger range does not match its checkpoint")
	}
	leaves := make([][32]byte, len(entries))
	for i, e := range entries {
		leaves[i] = e.EntryHash
	}
	if ledger.MerkleRoot(leaves) != cp.Body.MerkleRoot {
		return nil, errors.New("proof: recomputed Merkle root does not match the checkpoint")
	}
	return leaves, nil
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
		From int64 `json:"f"`
	}
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Checkpoint]{}, err
	}
	rows, err := q.Query(ctx, `SELECT from_seq FROM ledger.checkpoint
		WHERE (NOT $1::boolean OR from_seq < $2) ORDER BY from_seq DESC LIMIT $3`, has, k.From, pp.Fetch())
	if err != nil {
		return page.Page[Checkpoint]{}, err
	}
	froms, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return page.Page[Checkpoint]{}, err
	}
	l := make([]Checkpoint, 0, len(froms))
	for _, f := range froms {
		_, c, err := loadCheckpoint(ctx, q, f)
		if err != nil {
			return page.Page[Checkpoint]{}, err
		}
		l = append(l, *c)
	}
	return page.Build(l, pp, func(c Checkpoint) any {
		return struct {
			From int64 `json:"f"`
		}{c.FromSeq}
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

// GetHead reads the head and how far witnessed checkpoints reach.
func GetHead(ctx context.Context, q db.DBTX) (Head, error) {
	var h Head
	var hash []byte
	if err := q.QueryRow(ctx, `SELECT last_seq, last_hash FROM ledger.head WHERE id = 1`).Scan(&h.LastSeq, &hash); err != nil {
		return h, err
	}
	h.LastHash = hex.EncodeToString(hash)
	to, err := chain.WitnessedTo(ctx, q)
	if err != nil {
		return h, err
	}
	h.AnchoredTo = to
	if err := q.QueryRow(ctx, `
		SELECT max(w.confirmed_at) FROM ledger.witness w JOIN ledger.checkpoint c ON c.id = w.checkpoint_id
		 WHERE w.status = 'confirmed' AND c.to_seq <= $1`, to).Scan(&h.LastAnchoredAt); err != nil {
		return h, err
	}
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

// EntryProof is an entry with its inclusion proof, checkpoint and the
// portable bundle (anchoring spec s5).
type EntryProof struct {
	Entry      Entry       `json:"entry"`
	Inclusion  *Inclusion  `json:"inclusion"`
	Checkpoint *Checkpoint `json:"checkpoint"`
	Bundle     *Bundle     `json:"bundle"`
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
		return nil, notAnchored(seq)
	}
	b, err := BuildBundle(ctx, q, seq, nil, nil)
	if err != nil {
		return nil, err
	}
	return &EntryProof{Entry: *e, Inclusion: inc, Checkpoint: cp, Bundle: b}, nil
}

func notAnchored(seq int64) error {
	return apperr.NotFound("entry %d is not covered by a witnessed checkpoint yet", seq).WithCode("not_anchored")
}
