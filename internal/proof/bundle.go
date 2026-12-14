package proof

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/chain"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/jcs"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// BundleVersion is the proof bundle format version.
const BundleVersion = 1

// Bundle is the portable proof of anchoring spec s5. Its JSON is the
// interchange format (snake_case, as in the spec): `ledgerctl verify-proof`
// and any third-party verifier read it without access to our systems.
type Bundle struct {
	V          int              `json:"v"`
	Subject    *Subject         `json:"subject,omitempty"`
	Payload    json.RawMessage  `json:"payload,omitempty"` // RFC 8785 canonical business row
	Entry      BundleEntry      `json:"entry"`
	Inclusion  BundleInclusion  `json:"inclusion"`
	Checkpoint BundleCheckpoint `json:"checkpoint"`
	Witnesses  []BundleWitness  `json:"witnesses"`
	Notice     string           `json:"notice"`
}

// Subject is what the bundle is about.
type Subject struct {
	Kind       string    `json:"kind"` // source_snapshot | report
	ID         uuid.UUID `json:"id"`
	Version    *int      `json:"version,omitempty"`
	FileSHA256 string    `json:"file_sha256"`
}

// BundleEntry is the ledger entry, with the fields its hash covers.
type BundleEntry struct {
	Seq           int64     `json:"seq"`
	RecordedAt    time.Time `json:"recorded_at"`
	EntityType    string    `json:"entity_type"`
	EntityID      uuid.UUID `json:"entity_id"`
	Event         string    `json:"event"`
	PayloadSHA256 string    `json:"payload_sha256"`
	PrevHash      string    `json:"prev_hash"`
	EntryHash     string    `json:"entry_hash"`
}

// BundleInclusion is the RFC 6962 audit path of the entry in the checkpoint.
type BundleInclusion struct {
	LeafIndex int      `json:"leaf_index"`
	TreeSize  int      `json:"tree_size"`
	AuditPath []string `json:"audit_path"`
}

// BundleCheckpoint carries the exact signed body.
type BundleCheckpoint struct {
	Body json.RawMessage `json:"body"`
	Hash string          `json:"hash"`
	Sig  BundleSig       `json:"sig"`
}

// BundleSig is the checkpoint signature.
type BundleSig struct {
	Alg   string `json:"alg"`
	KeyID string `json:"key_id"`
	Value string `json:"value"` // base64 DER
}

// BundleWitness is one confirmed stamp. Fields depend on Type.
type BundleWitness struct {
	Type string `json:"type"` // rfc3161 | evm | fabric | simulated
	// rfc3161
	TSA         string `json:"tsa,omitempty"`
	GenTime     string `json:"gen_time,omitempty"`
	TokenDERB64 string `json:"token_der_b64,omitempty"` // DER TimeStampResp
	// evm
	ChainID     int64  `json:"chain_id,omitempty"`
	Contract    string `json:"contract,omitempty"`
	TxHash      string `json:"tx_hash,omitempty"`
	BlockNumber uint64 `json:"block_number,omitempty"`
	LogIndex    *uint  `json:"log_index,omitempty"`
	Submitter   string `json:"submitter,omitempty"`
	// fabric, simulated
	Ref string `json:"ref,omitempty"`
}

// Notice is printed with every bundle (spec s5, last paragraph).
const Notice = "This proof shows that the subject existed, unchanged, by the time of its witnesses. " +
	"It does not show that the record is current: withdrawal or supersession is a later ledger event, " +
	"and current status comes from the status API."

// BuildBundle assembles the bundle for ledger entry seq. subject and
// payload are optional (a document's bundle has both; a bare entry has
// neither). It answers 404 not_anchored until a witness has confirmed the
// covering checkpoint.
func BuildBundle(ctx context.Context, q db.DBTX, seq int64, subject *Subject, payload map[string]any) (*Bundle, error) {
	e, err := ledger.Get(ctx, q, seq)
	if err != nil {
		return nil, err
	}
	if e == nil {
		return nil, apperr.NotFound("no such ledger entry")
	}
	cp, err := chain.CheckpointCovering(ctx, q, seq)
	if err != nil {
		return nil, err
	}
	if cp == nil {
		return nil, notAnchored(seq)
	}
	recs, err := chain.WitnessesOf(ctx, q, cp.ID)
	if err != nil {
		return nil, err
	}
	b := &Bundle{V: BundleVersion, Subject: subject, Notice: Notice,
		Entry: BundleEntry{Seq: e.Seq, RecordedAt: e.RecordedAt.UTC(), EntityType: e.EntityType, EntityID: e.EntityID,
			Event: e.Event, PayloadSHA256: hex.EncodeToString(e.PayloadSHA256[:]), PrevHash: hex.EncodeToString(e.PrevHash[:]),
			EntryHash: hex.EncodeToString(e.EntryHash[:])},
		Checkpoint: BundleCheckpoint{Body: json.RawMessage(cp.Raw), Hash: cp.HashHex(),
			Sig: BundleSig{Alg: chain.Alg, KeyID: cp.KeyID, Value: base64.StdEncoding.EncodeToString(cp.Signature)}},
		Witnesses: []BundleWitness{},
	}
	for _, r := range recs {
		if r.Status != chain.StatusConfirmed {
			continue
		}
		w, err := bundleWitness(r)
		if err != nil {
			return nil, err
		}
		b.Witnesses = append(b.Witnesses, w)
	}
	if len(b.Witnesses) == 0 {
		return nil, notAnchored(seq)
	}
	if payload != nil {
		raw, err := jcs.Marshal(payload)
		if err != nil {
			return nil, err
		}
		b.Payload = raw
	}
	leaves, err := leavesOf(ctx, q, cp)
	if err != nil {
		return nil, err
	}
	idx := int(seq - cp.Body.FromSeq)
	b.Inclusion = BundleInclusion{LeafIndex: idx, TreeSize: len(leaves), AuditPath: []string{}}
	for _, p := range ledger.MerkleProof(leaves, idx) {
		b.Inclusion.AuditPath = append(b.Inclusion.AuditPath, hex.EncodeToString(p[:]))
	}
	return b, nil
}

func bundleWitness(r *chain.Record) (BundleWitness, error) {
	str := func(k string) string { s, _ := r.Proof[k].(string); return s }
	num := func(k string) (uint64, bool) {
		switch v := r.Proof[k].(type) {
		case float64:
			return uint64(v), true
		case json.Number:
			n, err := v.Int64()
			return uint64(n), err == nil //nolint:gosec // block numbers and indexes are small
		}
		return 0, false
	}
	switch r.Method {
	case chain.MethodRFC3161:
		if len(r.Evidence) == 0 {
			return BundleWitness{}, fmt.Errorf("proof: confirmed rfc3161 witness %s has no token", r.ID)
		}
		return BundleWitness{Type: r.Method, TSA: str("tsa"), GenTime: str("gen_time"),
			TokenDERB64: base64.StdEncoding.EncodeToString(r.Evidence)}, nil
	case chain.MethodEVM:
		w := BundleWitness{Type: r.Method, Contract: str("contract"), TxHash: str("tx_hash"), Submitter: str("submitter")}
		if id, ok := num("chain_id"); ok {
			w.ChainID = int64(id) //nolint:gosec // chain ids are small
		}
		w.BlockNumber, _ = num("block_number")
		if li, ok := num("log_index"); ok {
			u := uint(li)
			w.LogIndex = &u
		}
		return w, nil
	default:
		return BundleWitness{Type: r.Method, Ref: r.ExternalRef}, nil
	}
}
