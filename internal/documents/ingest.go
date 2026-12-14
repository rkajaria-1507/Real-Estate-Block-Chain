// Package documents owns source snapshots (immutable documents), who may see
// and open them, unlocking through the billing policy, downloads and the
// freshness ("N updates waiting") calculation.
package documents

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/blob"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
)

// IngestInput is everything needed to record one document as evidence.
type IngestInput struct {
	ID              uuid.UUID
	SourceSystem    string
	OrganisationID  uuid.UUID // holder of the snapshot
	PropertyUnitID  *uuid.UUID
	LandParcelID    *uuid.UUID
	Title           string
	RetrievedBy     uuid.UUID
	RetrievedAt     time.Time
	RetrievalMethod string
	SourceRecordRef string
	RecordAsOf      time.Time
	Object          blob.Stored
	LegalBasis      string
	Visibility      string
}

// PendingLedger is a ledger append the caller must perform at the END of its
// transaction (see ledger.Append). Ingest does not append itself so that a
// transaction recording several documents holds the chain lock only once,
// for the shortest time.
type PendingLedger struct {
	EntityType string
	EntityID   uuid.UUID
	Event      string
	Payload    map[string]any
	ActorID    *uuid.UUID
}

// Flush appends all pending entries.
func Flush(ctx context.Context, tx pgx.Tx, pending []PendingLedger) error {
	for _, p := range pending {
		if _, err := ledger.Append(ctx, tx, p.EntityType, p.EntityID, p.Event, p.Payload, p.ActorID); err != nil {
			return err
		}
	}
	return nil
}

// SeriesKey identifies "the same record" across retrievals (doc 05 s4).
// Without a source record reference a document is its own series.
func SeriesKey(sourceSystem string, subject uuid.UUID, sourceRecordRef string, snapshotID uuid.UUID) [32]byte {
	h := sha256.New()
	h.Write([]byte(sourceSystem))
	h.Write([]byte{0})
	h.Write(subject[:])
	h.Write([]byte{0})
	if ref := property.NormaliseIdentifier(sourceRecordRef); ref != "" {
		h.Write([]byte(ref))
	} else {
		h.Write(snapshotID[:])
	}
	var out [32]byte
	copy(out[:], h.Sum(nil))
	return out
}

// Ingest inserts a snapshot row. It returns the ledger entry to append.
func Ingest(ctx context.Context, tx pgx.Tx, in IngestInput) (PendingLedger, error) {
	var subject uuid.UUID
	switch {
	case in.PropertyUnitID != nil && in.LandParcelID == nil:
		subject = *in.PropertyUnitID
	case in.LandParcelID != nil && in.PropertyUnitID == nil:
		subject = *in.LandParcelID
	default:
		return PendingLedger{}, errors.New("documents: exactly one of unit or parcel is required")
	}
	series := SeriesKey(in.SourceSystem, subject, in.SourceRecordRef, in.ID)
	retrievedAt := in.RetrievedAt.UTC().Truncate(time.Microsecond)
	asOf := in.RecordAsOf.Format(time.DateOnly)

	_, err := tx.Exec(ctx, `
		INSERT INTO registry.source_snapshot (
		    id, source_system_code, organisation_id, property_unit_id, land_parcel_id, title,
		    retrieved_by, retrieved_at, retrieval_method, source_record_ref, record_as_of,
		    object_key, content_sha256, size_bytes, media_type, encryption_key_id,
		    legal_basis, visibility, series_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11,$12,$13,$14,$15,$16,$17,$18,$19)`,
		in.ID, in.SourceSystem, in.OrganisationID, in.PropertyUnitID, in.LandParcelID, in.Title,
		in.RetrievedBy, retrievedAt, in.RetrievalMethod, in.SourceRecordRef, asOf,
		in.Object.Key, in.Object.SHA256[:], in.Object.Size, in.Object.MediaType, in.Object.EncryptionKID,
		in.LegalBasis, in.Visibility, series[:])
	switch {
	case db.ConstraintName(err) == "source_snapshot_org_content_uq":
		return PendingLedger{}, apperr.Conflict("this exact document is already stored for this organisation")
	case db.ConstraintName(err) == "source_snapshot_as_of_not_future":
		return PendingLedger{}, apperr.Invalid("the record date cannot be after the date it was retrieved")
	case db.PgCode(err) == db.CodeCheckViolation:
		return PendingLedger{}, apperr.Invalid("document details are not valid: %s", db.ConstraintName(err))
	case err != nil:
		return PendingLedger{}, err
	}

	payload := snapshotPayload(in.ID, in.SourceSystem, in.OrganisationID, retrievedAt, in.RetrievalMethod, asOf,
		in.Object.SHA256[:], in.Visibility, series[:], in.PropertyUnitID, in.LandParcelID)
	actor := in.RetrievedBy
	return PendingLedger{EntityType: "source_snapshot", EntityID: in.ID, Event: "recorded", Payload: payload, ActorID: &actor}, nil
}

// snapshotPayload is the ledger payload of a recorded snapshot. No personal
// data: ids, codes, dates and hashes only. VerifySnapshots rebuilds it from
// the stored row, so both must use this function.
func snapshotPayload(id uuid.UUID, sourceSystem string, org uuid.UUID, retrievedAt time.Time, method, asOf string,
	sha []byte, visibility string, series []byte, unit, parcel *uuid.UUID) map[string]any {
	payload := map[string]any{
		"id":              id.String(),
		"sourceSystem":    sourceSystem,
		"organisationId":  org.String(),
		"retrievedAt":     retrievedAt.UTC().Format(time.RFC3339Nano),
		"retrievalMethod": method,
		"recordAsOf":      asOf,
		"contentSha256":   hex.EncodeToString(sha),
		"visibility":      visibility,
		"seriesKey":       hex.EncodeToString(series),
	}
	if unit != nil {
		payload["propertyUnitId"] = unit.String()
	} else if parcel != nil {
		payload["landParcelId"] = parcel.String()
	}
	return payload
}

// RowCheck is the result of re-hashing business rows against the ledger.
type RowCheck struct {
	Checked int64 `json:"checked"`
	// Mismatched lists snapshots whose stored row no longer hashes to the
	// payload recorded on the ledger, or that have no "recorded" entry.
	Mismatched []uuid.UUID `json:"mismatched"`
}

// VerifySnapshots rebuilds the ledger payload of every stored snapshot from
// its row and compares the hash with the "recorded" ledger entry. The chain
// check proves the ledger was not rewritten; this proves the rows it
// describes were not changed behind it (they are immutable by trigger, so a
// mismatch means someone with owner rights bypassed it).
func VerifySnapshots(ctx context.Context, q db.DBTX) (RowCheck, error) {
	out := RowCheck{Mismatched: []uuid.UUID{}}
	rows, err := q.Query(ctx, `
		SELECT s.id, s.source_system_code, s.organisation_id, s.retrieved_at, s.retrieval_method,
		       to_char(s.record_as_of, 'YYYY-MM-DD'), s.content_sha256, s.visibility, s.series_key,
		       s.property_unit_id, s.land_parcel_id,
		       (SELECT e.payload_sha256 FROM ledger.entry e
		         WHERE e.entity_type = 'source_snapshot' AND e.entity_id = s.id AND e.event = 'recorded'
		         ORDER BY e.seq LIMIT 1)
		  FROM registry.source_snapshot s ORDER BY s.id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id, org                   uuid.UUID
			system, method, asOf, vis string
			at                        time.Time
			sha, series, recorded     []byte
			unit, parcel              *uuid.UUID
		)
		if err := rows.Scan(&id, &system, &org, &at, &method, &asOf, &sha, &vis, &series, &unit, &parcel, &recorded); err != nil {
			return out, err
		}
		out.Checked++
		h, _, err := ledger.PayloadHash(snapshotPayload(id, system, org, at, method, asOf, sha, vis, series, unit, parcel))
		if err != nil {
			return out, err
		}
		if len(recorded) != 32 || !bytes.Equal(h[:], recorded) {
			out.Mismatched = append(out.Mismatched, id)
		}
	}
	return out, rows.Err()
}

// RecordedPayload rebuilds the ledger payload of snapshot id from its stored
// row and returns it with the seq of its "recorded" entry (0 if none). It
// goes into the snapshot's proof bundle, where anyone can re-hash it.
func RecordedPayload(ctx context.Context, q db.DBTX, id uuid.UUID) (map[string]any, int64, error) {
	var (
		org                       uuid.UUID
		system, method, asOf, vis string
		at                        time.Time
		sha, series               []byte
		unit, parcel              *uuid.UUID
		seq                       *int64
	)
	err := q.QueryRow(ctx, `
		SELECT s.source_system_code, s.organisation_id, s.retrieved_at, s.retrieval_method,
		       to_char(s.record_as_of, 'YYYY-MM-DD'), s.content_sha256, s.visibility, s.series_key,
		       s.property_unit_id, s.land_parcel_id,
		       (SELECT e.seq FROM ledger.entry e
		         WHERE e.entity_type = 'source_snapshot' AND e.entity_id = s.id AND e.event = 'recorded'
		         ORDER BY e.seq LIMIT 1)
		  FROM registry.source_snapshot s WHERE s.id = $1`, id).
		Scan(&system, &org, &at, &method, &asOf, &sha, &vis, &series, &unit, &parcel, &seq)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, apperr.NotFound("document not found")
	}
	if err != nil {
		return nil, 0, err
	}
	if seq == nil {
		return nil, 0, nil
	}
	return snapshotPayload(id, system, org, at, method, asOf, sha, vis, series, unit, parcel), *seq, nil
}
