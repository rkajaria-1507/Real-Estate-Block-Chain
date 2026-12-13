package ledger

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// Append adds an entry through ledger.append(). Call it as the LAST statement
// of the business transaction: it takes the chain's single head-row lock and
// holds it until commit.
func Append(ctx context.Context, tx pgx.Tx, entityType string, entityID uuid.UUID, event string,
	payload map[string]any, actorID *uuid.UUID) (Entry, error) {
	ph, _, err := PayloadHash(payload)
	if err != nil {
		return Entry{}, err
	}
	row := tx.QueryRow(ctx, `SELECT seq, recorded_at, entity_type, entity_id, event, payload_sha256, prev_hash, entry_hash, actor_id
	                           FROM ledger.append($1, $2, $3, $4, $5)`,
		entityType, entityID, event, ph[:], actorID)
	return scanEntry(row)
}

// Head is the current end of the chain.
type Head struct {
	LastSeq  int64
	LastHash [32]byte
}

// GetHead reads the head row.
func GetHead(ctx context.Context, q db.DBTX) (Head, error) {
	var h Head
	var hash []byte
	if err := q.QueryRow(ctx, `SELECT last_seq, last_hash FROM ledger.head WHERE id = 1`).Scan(&h.LastSeq, &hash); err != nil {
		return h, err
	}
	copy(h.LastHash[:], hash)
	return h, nil
}

// Range returns entries with from <= seq <= to, ordered by seq.
func Range(ctx context.Context, q db.DBTX, from, to int64) ([]Entry, error) {
	rows, err := q.Query(ctx, `SELECT seq, recorded_at, entity_type, entity_id, event, payload_sha256, prev_hash, entry_hash, actor_id
	                             FROM ledger.entry WHERE seq BETWEEN $1 AND $2 ORDER BY seq`, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// LatestFor returns the most recent entry about an entity, if any.
func LatestFor(ctx context.Context, q db.DBTX, entityType string, entityID uuid.UUID) (*Entry, error) {
	row := q.QueryRow(ctx, `SELECT seq, recorded_at, entity_type, entity_id, event, payload_sha256, prev_hash, entry_hash, actor_id
	                          FROM ledger.entry WHERE entity_type = $1 AND entity_id = $2 ORDER BY seq DESC LIMIT 1`,
		entityType, entityID)
	e, err := scanEntry(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}

func scanEntry(row pgx.Row) (Entry, error) {
	var e Entry
	var ph, prev, eh []byte
	if err := row.Scan(&e.Seq, &e.RecordedAt, &e.EntityType, &e.EntityID, &e.Event, &ph, &prev, &eh, &e.ActorID); err != nil {
		return e, err
	}
	if len(ph) != 32 || len(prev) != 32 || len(eh) != 32 {
		return e, fmt.Errorf("ledger: entry %d has malformed hashes", e.Seq)
	}
	copy(e.PayloadSHA256[:], ph)
	copy(e.PrevHash[:], prev)
	copy(e.EntryHash[:], eh)
	return e, nil
}

// VerifyResult reports the outcome of a verification run.
type VerifyResult struct {
	Checked     int64  `json:"checked"`
	FirstBadSeq *int64 `json:"firstBadSeq"` // nil means intact
	Reason      string `json:"reason,omitempty"`
}

// VerifyGo recomputes every hash in Go, independent of the SQL function,
// streaming in pages so memory stays flat on long chains.
func VerifyGo(ctx context.Context, q db.DBTX) (VerifyResult, error) {
	const page = 5000
	var res VerifyResult
	var prev [32]byte
	expected := int64(1)
	for {
		entries, err := Range(ctx, q, expected, expected+page-1)
		if err != nil {
			return res, err
		}
		for _, e := range entries {
			bad := func(reason string) (VerifyResult, error) {
				s := e.Seq
				res.FirstBadSeq, res.Reason = &s, reason
				return res, nil
			}
			if e.Seq != expected {
				s := expected
				res.FirstBadSeq, res.Reason = &s, "gap in sequence"
				return res, nil
			}
			if e.PrevHash != prev {
				return bad("prev_hash does not match previous entry_hash")
			}
			h, err := e.Recompute()
			if err != nil {
				return res, err
			}
			if h != e.EntryHash {
				return bad("entry_hash does not match its contents")
			}
			prev = e.EntryHash
			expected++
			res.Checked++
		}
		if len(entries) < page {
			break
		}
	}
	head, err := GetHead(ctx, q)
	if err != nil {
		return res, err
	}
	if head.LastSeq != expected-1 || head.LastHash != prev {
		s := head.LastSeq
		res.FirstBadSeq, res.Reason = &s, "head row does not match the last entry"
	}
	return res, nil
}

// VerifySQL runs ledger.verify_chain() in the database.
func VerifySQL(ctx context.Context, q db.DBTX) (VerifyResult, error) {
	var res VerifyResult
	err := q.QueryRow(ctx, `SELECT first_bad_seq, checked FROM ledger.verify_chain()`).Scan(&res.FirstBadSeq, &res.Checked)
	if res.FirstBadSeq != nil {
		res.Reason = "ledger.verify_chain reported a mismatch"
	}
	return res, err
}

// Before returns up to limit entries with seq < before (0: from the head),
// newest first, optionally only those about one entity type and/or id.
func Before(ctx context.Context, q db.DBTX, before int64, entityType string, entityID *uuid.UUID, limit int) ([]Entry, error) {
	rows, err := q.Query(ctx, `SELECT seq, recorded_at, entity_type, entity_id, event, payload_sha256, prev_hash, entry_hash, actor_id
	                             FROM ledger.entry
	                            WHERE ($1 = 0 OR seq < $1) AND ($2 = '' OR entity_type = $2) AND ($3::uuid IS NULL OR entity_id = $3)
	                            ORDER BY seq DESC LIMIT $4`, before, entityType, entityID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Get returns entry seq, or nil when there is none.
func Get(ctx context.Context, q db.DBTX, seq int64) (*Entry, error) {
	e, err := scanEntry(q.QueryRow(ctx, `SELECT seq, recorded_at, entity_type, entity_id, event, payload_sha256, prev_hash, entry_hash, actor_id
	                                       FROM ledger.entry WHERE seq = $1`, seq))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &e, nil
}
