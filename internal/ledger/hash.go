// Package ledger reads and verifies the hash-chained ledger (doc 03) and
// appends to it through the database function ledger.append().
//
// The hash is computed in SQL at append time so that application code cannot
// write a malformed entry. This package re-implements the same encoding in Go
// so the chain can be verified independently of the database (ledgerctl), and
// the tests check both implementations against the same vectors.
package ledger

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/jcs"
)

// Entry is one row of ledger.entry.
type Entry struct {
	Seq           int64
	RecordedAt    time.Time
	EntityType    string
	EntityID      uuid.UUID
	Event         string
	PayloadSHA256 [32]byte
	PrevHash      [32]byte
	EntryHash     [32]byte
	ActorID       *uuid.UUID
}

// ComputeHash implements doc 03 s1.2:
//
//	SHA-256( prev_hash || be64(seq) || be64(recorded_at unix micros)
//	       || be16(len(entity_type)) || entity_type || entity_id (16 bytes)
//	       || be16(len(event)) || event || payload_sha256 )
//
// Length prefixes and fixed-width integers make the encoding injective.
func ComputeHash(prev [32]byte, seq int64, recordedAt time.Time, entityType string,
	entityID uuid.UUID, event string, payload [32]byte) ([32]byte, error) {
	if len(entityType) > 0xFFFF || len(event) > 0xFFFF {
		return [32]byte{}, fmt.Errorf("ledger: field too long")
	}
	h := sha256.New()
	h.Write(prev[:])
	var b8 [8]byte
	binary.BigEndian.PutUint64(b8[:], uint64(seq))
	h.Write(b8[:])
	binary.BigEndian.PutUint64(b8[:], uint64(recordedAt.UnixMicro()))
	h.Write(b8[:])
	var b2 [2]byte
	binary.BigEndian.PutUint16(b2[:], uint16(len(entityType)))
	h.Write(b2[:])
	h.Write([]byte(entityType))
	h.Write(entityID[:])
	binary.BigEndian.PutUint16(b2[:], uint16(len(event)))
	h.Write(b2[:])
	h.Write([]byte(event))
	h.Write(payload[:])
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out, nil
}

// Recompute returns the hash this entry should have.
func (e Entry) Recompute() ([32]byte, error) {
	return ComputeHash(e.PrevHash, e.Seq, e.RecordedAt, e.EntityType, e.EntityID, e.Event, e.PayloadSHA256)
}

// PayloadHash returns the SHA-256 of the RFC 8785 (JCS) canonical JSON of v.
// Floats are rejected: no payload needs them, and their canonical form is
// where implementations most often disagree.
func PayloadHash(v map[string]any) ([32]byte, []byte, error) {
	if err := checkPayload(v); err != nil {
		return [32]byte{}, nil, err
	}
	buf, err := jcs.Marshal(v)
	if err != nil {
		return [32]byte{}, nil, err
	}
	return sha256.Sum256(buf), buf, nil
}

func checkPayload(v any) error {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if err := checkPayload(x); err != nil {
				return fmt.Errorf("%s: %w", k, err)
			}
		}
	case []any:
		for _, x := range t {
			if err := checkPayload(x); err != nil {
				return err
			}
		}
	case string, bool, nil, int, int32, int64, uint32, uint64:
	case float32, float64:
		return fmt.Errorf("ledger payload: floats are not allowed (canonical form differs)")
	default:
		return fmt.Errorf("ledger payload: unsupported type %T", v)
	}
	return nil
}
