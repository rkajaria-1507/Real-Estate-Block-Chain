// Package documents owns source snapshots (immutable documents), who may see
// and open them, unlocking through the billing policy, downloads and the
// freshness ("N updates waiting") calculation.
package documents

import (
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

	// No personal data in the payload: ids, codes, dates and hashes only.
	payload := map[string]any{
		"id":              in.ID.String(),
		"sourceSystem":    in.SourceSystem,
		"organisationId":  in.OrganisationID.String(),
		"retrievedAt":     retrievedAt.Format(time.RFC3339Nano),
		"retrievalMethod": in.RetrievalMethod,
		"recordAsOf":      asOf,
		"contentSha256":   hex.EncodeToString(in.Object.SHA256[:]),
		"visibility":      in.Visibility,
		"seriesKey":       hex.EncodeToString(series[:]),
	}
	if in.PropertyUnitID != nil {
		payload["propertyUnitId"] = in.PropertyUnitID.String()
	} else {
		payload["landParcelId"] = in.LandParcelID.String()
	}
	actor := in.RetrievedBy
	return PendingLedger{EntityType: "source_snapshot", EntityID: in.ID, Event: "recorded", Payload: payload, ActorID: &actor}, nil
}
