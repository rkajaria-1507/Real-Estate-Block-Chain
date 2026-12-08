package documents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/billing"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/blob"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
)

// Service implements the document bank.
type Service struct {
	pool         *pgxpool.Pool
	blobs        blob.Store
	policy       billing.Policy
	sharing      config.SharingMode
	catalogKinds map[string]bool
	maxUpload    int64
}

// Options configures the service.
type Options struct {
	Sharing         config.SharingMode
	CatalogOrgKinds []string
	MaxUploadBytes  int64
}

// NewService builds the service.
func NewService(pool *pgxpool.Pool, blobs blob.Store, policy billing.Policy, o Options) *Service {
	kinds := map[string]bool{}
	for _, k := range o.CatalogOrgKinds {
		kinds[k] = true
	}
	return &Service{pool: pool, blobs: blobs, policy: policy, sharing: o.Sharing, catalogKinds: kinds, maxUpload: o.MaxUploadBytes}
}

// Policy returns the active billing policy name.
func (s *Service) Policy() string { return s.policy.Name() }

// Document is a snapshot as one viewer sees it.
type Document struct {
	ID              uuid.UUID  `json:"id"`
	Title           string     `json:"title"`
	SourceSystem    string     `json:"sourceSystem"`
	SourceLabel     string     `json:"sourceLabel"`
	Custodian       string     `json:"custodian"`
	RetrievalMethod string     `json:"retrievalMethod"`
	SourceRecordRef string     `json:"sourceRecordRef,omitempty"`
	RecordAsOf      time.Time  `json:"recordAsOf"`
	RetrievedAt     time.Time  `json:"retrievedAt"`
	ContentSHA256   string     `json:"contentSha256"`
	SizeBytes       int64      `json:"sizeBytes"`
	MediaType       string     `json:"mediaType"`
	Visibility      string     `json:"visibility"`
	PropertyUnitID  *uuid.UUID `json:"propertyUnitId,omitempty"`
	LandParcelID    *uuid.UUID `json:"landParcelId,omitempty"`
	WithdrawnAt     *time.Time `json:"withdrawnAt,omitempty"`

	// Access state for the viewer.
	Owned      bool       `json:"owned"`
	Unlocked   bool       `json:"unlocked"`
	UnlockedAt *time.Time `json:"unlockedAt,omitempty"`

	// Freshness (doc 05 s4), computed at read time, never stored.
	LatestAsOf     time.Time `json:"latestAsOf"`
	UpdatesWaiting int       `json:"updatesWaiting"`

	PropertyLabel string `json:"propertyLabel,omitempty"`
}

// CanOpen reports whether the viewer may download the content.
func (d Document) CanOpen() bool { return d.Owned || d.Unlocked }

// visibleTo is the WHERE fragment deciding whether organisation $1 may see
// snapshot s. $2 says whether catalog sharing applies to this organisation.
const visibleTo = `(s.organisation_id = $1
     OR EXISTS (SELECT 1 FROM portal.document_audience da WHERE da.snapshot_id = s.id AND da.organisation_id = $1)
     OR ($2::boolean AND s.visibility = 'catalog'))`

// docSelect yields one Document row for organisation $1. Staff use the
// same query with $3 = true to see everything.
const docSelect = `
	SELECT s.id, s.title, s.source_system_code, ss.label, ss.custodian, s.retrieval_method,
	       COALESCE(s.source_record_ref, ''), s.record_as_of, s.retrieved_at, s.content_sha256,
	       s.size_bytes, s.media_type, s.visibility, s.property_unit_id, s.land_parcel_id, w.withdrawn_at,
	       s.organisation_id = $1 AS owned,
	       e.created_at,
	       (SELECT max(s2.record_as_of) FROM registry.source_snapshot s2
	         WHERE s2.series_key = s.series_key
	           AND NOT EXISTS (SELECT 1 FROM registry.snapshot_withdrawal w2 WHERE w2.snapshot_id = s2.id)
	           AND ($3::boolean OR ` + "(s2.organisation_id = $1 OR EXISTS (SELECT 1 FROM portal.document_audience da WHERE da.snapshot_id = s2.id AND da.organisation_id = $1) OR ($2::boolean AND s2.visibility = 'catalog'))" + `)) AS latest_as_of,
	       (SELECT count(*) FROM registry.source_snapshot s2
	         WHERE s2.series_key = s.series_key AND s2.record_as_of > s.record_as_of
	           AND NOT EXISTS (SELECT 1 FROM registry.snapshot_withdrawal w2 WHERE w2.snapshot_id = s2.id)
	           AND s2.organisation_id <> $1
	           AND NOT EXISTS (SELECT 1 FROM portal.entitlement e2 WHERE e2.snapshot_id = s2.id AND e2.organisation_id = $1)
	           AND ($3::boolean OR ` + "(EXISTS (SELECT 1 FROM portal.document_audience da WHERE da.snapshot_id = s2.id AND da.organisation_id = $1) OR ($2::boolean AND s2.visibility = 'catalog'))" + `)) AS updates_waiting,
	       COALESCE(u.label, pu.label, '') AS property_label
	  FROM registry.source_snapshot s
	  JOIN registry.source_system ss ON ss.code = s.source_system_code
	  LEFT JOIN registry.snapshot_withdrawal w ON w.snapshot_id = s.id
	  LEFT JOIN portal.entitlement e ON e.snapshot_id = s.id AND e.organisation_id = $1
	  LEFT JOIN registry.property_unit u ON u.id = s.property_unit_id
	  LEFT JOIN LATERAL (SELECT pu.label FROM registry.unit_parcel up JOIN registry.property_unit pu ON pu.id = up.property_unit_id
	                      WHERE up.land_parcel_id = s.land_parcel_id ORDER BY pu.created_at LIMIT 1) pu ON true`

func scanDoc(row pgx.CollectableRow) (Document, error) {
	var d Document
	var sha []byte
	var latest *time.Time
	err := row.Scan(&d.ID, &d.Title, &d.SourceSystem, &d.SourceLabel, &d.Custodian, &d.RetrievalMethod,
		&d.SourceRecordRef, &d.RecordAsOf, &d.RetrievedAt, &sha, &d.SizeBytes, &d.MediaType, &d.Visibility,
		&d.PropertyUnitID, &d.LandParcelID, &d.WithdrawnAt, &d.Owned, &d.UnlockedAt, &latest, &d.UpdatesWaiting,
		&d.PropertyLabel)
	d.ContentSHA256 = hex.EncodeToString(sha)
	d.Unlocked = d.UnlockedAt != nil
	if latest != nil {
		d.LatestAsOf = *latest
	} else {
		d.LatestAsOf = d.RecordAsOf
	}
	return d, err
}

func (s *Service) catalogFor(p *auth.Principal) bool {
	return s.sharing == config.SharingCatalog && s.catalogKinds[p.OrgKind]
}

// ForProperty lists the documents about a property (and the land under it)
// that the caller may see, newest record first.
func (s *Service) ForProperty(ctx context.Context, p *auth.Principal, unitID uuid.UUID) ([]Document, error) {
	ok, err := property.CanSee(ctx, s.pool, p, unitID)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperr.NotFound("property not found")
	}
	staff := p.Can(auth.PermPlatformReadAll)
	rows, err := s.pool.Query(ctx, docSelect+`
	 WHERE (s.property_unit_id = $4
	        OR s.land_parcel_id IN (SELECT land_parcel_id FROM registry.unit_parcel WHERE property_unit_id = $4))
	   AND ($3::boolean OR `+visibleTo+`)
	 ORDER BY s.source_system_code, s.record_as_of DESC, s.retrieved_at DESC`,
		p.OrgID, s.catalogFor(p), staff, unitID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanDoc)
}

// Library lists every document the caller can see across its properties
// ("All lands documents").
func (s *Service) Library(ctx context.Context, p *auth.Principal) ([]Document, error) {
	staff := p.Can(auth.PermPlatformReadAll)
	rows, err := s.pool.Query(ctx, docSelect+`
	 WHERE ($3::boolean OR `+visibleTo+`)
	 ORDER BY property_label, s.record_as_of DESC
	 LIMIT 1000`, p.OrgID, s.catalogFor(p), staff)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanDoc)
}

// Get returns one document if the caller may see it. Not visible and not
// existing are the same answer, so ids cannot be probed.
func (s *Service) Get(ctx context.Context, p *auth.Principal, id uuid.UUID) (*Document, error) {
	return s.get(ctx, s.pool, p, id)
}

func (s *Service) get(ctx context.Context, q db.DBTX, p *auth.Principal, id uuid.UUID) (*Document, error) {
	staff := p.Can(auth.PermPlatformReadAll)
	rows, err := q.Query(ctx, docSelect+` WHERE s.id = $4 AND ($3::boolean OR `+visibleTo+`)`,
		p.OrgID, s.catalogFor(p), staff, id)
	if err != nil {
		return nil, err
	}
	d, err := pgx.CollectExactlyOneRow(rows, scanDoc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("document not found")
	}
	return &d, err
}

// Quote tells the caller what unlocking would cost under the active policy.
func (s *Service) Quote(ctx context.Context, p *auth.Principal, id uuid.UUID) (billing.Quote, error) {
	d, err := s.Get(ctx, p, id)
	if err != nil {
		return billing.Quote{}, err
	}
	return s.policy.Quote(ctx, s.pool, billing.Request{
		OrganisationID: p.OrgID, OrgKind: p.OrgKind, ActorID: p.ActorID, SnapshotID: d.ID,
		SourceSystem: d.SourceSystem, RecordAsOf: d.RecordAsOf,
	})
}

// Entitlement is the result of an unlock.
type Entitlement struct {
	ID          uuid.UUID `json:"id"`
	SnapshotID  uuid.UUID `json:"documentId"`
	Policy      string    `json:"policy"`
	PriceMinor  int64     `json:"priceMinor"`
	PriceUnit   string    `json:"priceUnit"`
	RecordAsOf  time.Time `json:"recordAsOf"`
	CreatedAt   time.Time `json:"createdAt"`
	AlreadyHeld bool      `json:"alreadyHeld"`
	Owned       bool      `json:"owned"`
}

// Unlock grants the caller's organisation permanent access to a document,
// charging through the billing policy. It is idempotent twice over: a repeat
// unlock of the same document returns the existing entitlement without
// charging, and a retried request with the same idempotency key does too.
func (s *Service) Unlock(ctx context.Context, p *auth.Principal, id uuid.UUID, idemKey string) (Entitlement, error) {
	if err := p.Require(auth.PermDocumentUnlock); err != nil {
		return Entitlement{}, err
	}
	idemKey = strings.TrimSpace(idemKey)
	if len(idemKey) < 8 || len(idemKey) > 200 {
		return Entitlement{}, apperr.Invalid("Idempotency-Key must be 8 to 200 characters")
	}
	var out Entitlement
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		d, err := s.get(ctx, tx, p, id)
		if err != nil {
			return err
		}
		if d.Owned {
			out = Entitlement{SnapshotID: d.ID, Owned: true, RecordAsOf: d.RecordAsOf}
			return nil
		}
		if existing, err := findEntitlement(ctx, tx, p.OrgID, d.ID); err != nil || existing != nil {
			if existing != nil {
				out = *existing
				out.AlreadyHeld = true
			}
			return err
		}
		if d.WithdrawnAt != nil {
			return apperr.Conflict("this document was withdrawn on %s and can no longer be unlocked", d.WithdrawnAt.Format(time.DateOnly))
		}
		req := billing.Request{
			OrganisationID: p.OrgID, OrgKind: p.OrgKind, ActorID: p.ActorID, SnapshotID: d.ID,
			SourceSystem: d.SourceSystem, RecordAsOf: d.RecordAsOf, IdempotencyKey: idemKey,
		}
		quote, err := s.policy.Quote(ctx, tx, req)
		if err != nil {
			return err
		}
		if !quote.Allowed {
			return apperr.Forbidden("%s", quote.DenyReason)
		}
		entID := ids.New()
		var created time.Time
		err = tx.QueryRow(ctx, `
			INSERT INTO portal.entitlement (id, organisation_id, snapshot_id, policy, price_minor, price_unit,
			                                idempotency_key, unlocked_by, record_as_of)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT DO NOTHING
			RETURNING created_at`,
			entID, p.OrgID, d.ID, s.policy.Name(), quote.PriceMinor, quote.PriceUnit, idemKey, p.ActorID,
			d.RecordAsOf.Format(time.DateOnly)).Scan(&created)
		if errors.Is(err, pgx.ErrNoRows) {
			// Lost a race with a concurrent unlock of the same document (fine,
			// return theirs) or the key was already used for another document.
			existing, err := findEntitlement(ctx, tx, p.OrgID, d.ID)
			if err != nil {
				return err
			}
			if existing == nil {
				return apperr.Conflict("this Idempotency-Key was already used for a different document")
			}
			out = *existing
			out.AlreadyHeld = true
			return nil
		}
		if err != nil {
			return err
		}
		charge, err := s.policy.Charge(ctx, tx, req, quote)
		if err != nil {
			return err
		}
		if charge.PriceMinor != quote.PriceMinor || charge.PriceUnit != quote.PriceUnit {
			return fmt.Errorf("billing policy %s charged %d %s, quoted %d %s",
				s.policy.Name(), charge.PriceMinor, charge.PriceUnit, quote.PriceMinor, quote.PriceUnit)
		}
		out = Entitlement{ID: entID, SnapshotID: d.ID, Policy: s.policy.Name(), PriceMinor: quote.PriceMinor,
			PriceUnit: quote.PriceUnit, RecordAsOf: d.RecordAsOf, CreatedAt: created}
		actor := p.ActorID
		_, err = ledger.Append(ctx, tx, "entitlement", entID, "granted", map[string]any{
			"id": entID.String(), "organisationId": p.OrgID.String(), "snapshotId": d.ID.String(),
			"policy": s.policy.Name(), "priceMinor": quote.PriceMinor, "priceUnit": quote.PriceUnit,
		}, &actor)
		return err
	})
	return out, err
}

func findEntitlement(ctx context.Context, q db.DBTX, org, snapshot uuid.UUID) (*Entitlement, error) {
	var e Entitlement
	err := q.QueryRow(ctx, `SELECT id, snapshot_id, policy, price_minor, price_unit, record_as_of, created_at
	                          FROM portal.entitlement WHERE organisation_id = $1 AND snapshot_id = $2`, org, snapshot).
		Scan(&e.ID, &e.SnapshotID, &e.Policy, &e.PriceMinor, &e.PriceUnit, &e.RecordAsOf, &e.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &e, err
}

// Content is an opened document.
type Content struct {
	Document Document
	Bytes    []byte
	Object   string
}

// Open returns a document's bytes for download or inline viewing, after
// checking access and writing the access log. The log row is committed
// before any byte is returned: an access we cannot record does not happen.
func (s *Service) Open(ctx context.Context, p *auth.Principal, id uuid.UUID, action, purpose string) (*Content, error) {
	if action != "view" && action != "download" {
		return nil, fmt.Errorf("documents: bad action %q", action)
	}
	purpose = strings.TrimSpace(purpose)
	if purpose == "" {
		purpose = "portal " + action
	}
	if len(purpose) > 200 {
		purpose = purpose[:200]
	}
	d, err := s.Get(ctx, p, id)
	if err != nil {
		return nil, err
	}
	staff := p.Can(auth.PermPlatformReadAll)
	if !d.CanOpen() && !staff {
		return nil, apperr.Forbidden("unlock this document to open it")
	}
	if d.WithdrawnAt != nil && !staff {
		return nil, apperr.NotFound("this document is no longer available since %s", d.WithdrawnAt.Format(time.DateOnly))
	}
	var key string
	if err := s.pool.QueryRow(ctx, `SELECT object_key FROM registry.source_snapshot WHERE id = $1`, id).Scan(&key); err != nil {
		return nil, err
	}
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO portal.access_log (actor_id, organisation_id, snapshot_id, action, purpose)
		VALUES ($1,$2,$3,$4,$5)`, p.ActorID, p.OrgID, id, action, purpose); err != nil {
		return nil, err
	}
	b, err := s.blobs.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	// Defence in depth: GCM already authenticates the bytes, but the hash on
	// the ledger is the promise we make, so check against that too.
	if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != d.ContentSHA256 {
		return nil, fmt.Errorf("documents: content hash mismatch for %s: stored object does not match the ledger", id)
	}
	return &Content{Document: *d, Bytes: b, Object: key}, nil
}

// AccessEntry is one access-log row.
type AccessEntry struct {
	At      time.Time `json:"at"`
	Action  string    `json:"action"`
	Org     string    `json:"organisation"`
	Purpose string    `json:"purpose"`
}

// AccessLog returns recent accesses for a document. Customers see only their
// own organisation's accesses; staff see all.
func (s *Service) AccessLog(ctx context.Context, p *auth.Principal, id uuid.UUID) ([]AccessEntry, error) {
	if _, err := s.Get(ctx, p, id); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT l.at, l.action, o.legal_name, l.purpose FROM portal.access_log l
		  JOIN registry.organisation o ON o.id = l.organisation_id
		 WHERE l.snapshot_id = $1 AND ($2::boolean OR l.organisation_id = $3)
		 ORDER BY l.at DESC LIMIT 50`, id, p.Can(auth.PermPlatformReadAll), p.OrgID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (AccessEntry, error) {
		var a AccessEntry
		err := r.Scan(&a.At, &a.Action, &a.Org, &a.Purpose)
		return a, err
	})
}

// SourceSystem is a source a document can come from.
type SourceSystem struct {
	Code            string `json:"code"`
	Label           string `json:"label"`
	RecordKind      string `json:"recordKind"`
	CatalogEligible bool   `json:"catalogEligible"`
}

// SourceSystems lists sources staff can ingest from (not customer uploads).
func (s *Service) SourceSystems(ctx context.Context) ([]SourceSystem, error) {
	rows, err := s.pool.Query(ctx, `SELECT code, label, record_kind, catalog_eligible FROM registry.source_system
	                                  WHERE code <> 'customer_document' ORDER BY label`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SourceSystem])
}

// SourcedInput is a record the platform obtained itself.
type SourcedInput struct {
	PropertyUnitID  uuid.UUID
	SourceSystem    string
	Title           string
	RetrievalMethod string
	SourceRecordRef string
	RecordAsOf      time.Time
	SearchRequestID *uuid.UUID // grants the requesting organisation sight of it
	Filename        string
	Body            io.Reader
}

var sourcedMethods = map[string]bool{"certified_copy": true, "rti": true, "public_portal_by_customer": true, "api": true}

// IngestSourced stores a platform-obtained record. Upload happens before the
// transaction; if the transaction fails the object is orphaned and removed
// later by the sweeper (doc 01 s7).
func (s *Service) IngestSourced(ctx context.Context, p *auth.Principal, in SourcedInput) (uuid.UUID, error) {
	if err := p.Require(auth.PermDocumentIngest); err != nil {
		return uuid.Nil, err
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || len(in.Title) > 200 {
		return uuid.Nil, apperr.Invalid("give the document a title (max 200 characters)")
	}
	if !sourcedMethods[in.RetrievalMethod] {
		return uuid.Nil, apperr.Invalid("choose how the record was obtained")
	}
	if in.SourceSystem == "customer_document" {
		return uuid.Nil, apperr.Invalid("customer documents come in through the review queue")
	}
	if in.RecordAsOf.IsZero() {
		return uuid.Nil, apperr.Invalid("give the date the record is as of")
	}
	var recordKind string
	var catalogEligible bool
	err := s.pool.QueryRow(ctx, `SELECT record_kind, catalog_eligible FROM registry.source_system WHERE code = $1`, in.SourceSystem).
		Scan(&recordKind, &catalogEligible)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, apperr.Invalid("unknown source")
	}
	if err != nil {
		return uuid.Nil, err
	}

	snapID := ids.New()
	stored, err := s.blobs.Put(ctx, "obj/"+snapID.String(), in.Body, s.maxUpload)
	if err != nil {
		return uuid.Nil, err
	}
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		var platformOrg uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM registry.organisation WHERE kind = 'platform'`).Scan(&platformOrg); err != nil {
			return err
		}
		unit, parcel, err := subjectFor(ctx, tx, in.PropertyUnitID, recordKind)
		if err != nil {
			return err
		}
		var reqOrg uuid.UUID
		if in.SearchRequestID != nil {
			var status string
			var reqUnit *uuid.UUID
			err := tx.QueryRow(ctx, `SELECT organisation_id, status, property_unit_id FROM portal.search_request WHERE id = $1 FOR UPDATE`,
				*in.SearchRequestID).Scan(&reqOrg, &status, &reqUnit)
			if errors.Is(err, pgx.ErrNoRows) {
				return apperr.NotFound("search request not found")
			}
			if err != nil {
				return err
			}
			if status != "sourcing" {
				return apperr.Conflict("start sourcing the request before attaching documents")
			}
			if reqUnit == nil || *reqUnit != in.PropertyUnitID {
				return apperr.Invalid("the document must be about the property the request is matched to")
			}
		}
		visibility := "private"
		if catalogEligible {
			visibility = "catalog"
		}
		pending, err := Ingest(ctx, tx, IngestInput{
			ID: snapID, SourceSystem: in.SourceSystem, OrganisationID: platformOrg,
			PropertyUnitID: unit, LandParcelID: parcel, Title: in.Title,
			RetrievedBy: p.ActorID, RetrievedAt: time.Now(), RetrievalMethod: in.RetrievalMethod,
			SourceRecordRef: in.SourceRecordRef, RecordAsOf: in.RecordAsOf, Object: stored,
			LegalBasis: "public_record", Visibility: visibility,
		})
		if err != nil {
			return err
		}
		if in.SearchRequestID != nil {
			if _, err := tx.Exec(ctx, `
				INSERT INTO portal.document_audience (snapshot_id, organisation_id, reason, search_request_id, granted_by)
				VALUES ($1,$2,'search_request',$3,$4)`, snapID, reqOrg, *in.SearchRequestID, p.ActorID); err != nil {
				return err
			}
		}
		return Flush(ctx, tx, []PendingLedger{pending})
	})
	if err != nil {
		// best effort: the sweeper catches it if this fails too
		_ = s.blobs.Delete(context.WithoutCancel(ctx), stored.Key)
		return uuid.Nil, err
	}
	return snapID, nil
}

// subjectFor attaches land records (record of rights) to the parcel under a
// plot or house when there is exactly one, and everything else to the unit.
func subjectFor(ctx context.Context, tx pgx.Tx, unitID uuid.UUID, recordKind string) (*uuid.UUID, *uuid.UUID, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM registry.property_unit WHERE id = $1)`, unitID).Scan(&exists); err != nil {
		return nil, nil, err
	}
	if !exists {
		return nil, nil, apperr.NotFound("property not found")
	}
	if recordKind == "record_of_rights" {
		rows, err := tx.Query(ctx, `SELECT land_parcel_id FROM registry.unit_parcel WHERE property_unit_id = $1 LIMIT 2`, unitID)
		if err != nil {
			return nil, nil, err
		}
		parcels, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return nil, nil, err
		}
		if len(parcels) == 1 {
			return nil, &parcels[0], nil
		}
	}
	return &unitID, nil, nil
}

// PutUpload stores a customer upload (used by the review package).
func (s *Service) PutUpload(ctx context.Context, key string, r io.Reader) (blob.Stored, error) {
	return s.blobs.Put(ctx, key, r, s.maxUpload)
}

// ReadObject returns raw stored bytes by key, for staff review of files that
// are not yet snapshots. Callers must authorise.
func (s *Service) ReadObject(ctx context.Context, key string) ([]byte, error) {
	return s.blobs.Get(ctx, key)
}

// DeleteObject removes a stored object (used to clean up after a failed
// transaction; the sweeper is the backstop).
func (s *Service) DeleteObject(ctx context.Context, key string) error {
	return s.blobs.Delete(ctx, key)
}
