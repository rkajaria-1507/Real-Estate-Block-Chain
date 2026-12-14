package integration

import (
	"bytes"
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/integrity"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/dates"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/review"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/searchreq"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/testutil"
)

type world struct {
	a                        *app.App
	admin, reviewer, sourcer *auth.Principal
	firm, firmMember, other  *auth.Principal
	owner                    *auth.Principal
	ward, mouza              uuid.UUID
}

func setup(t *testing.T, mutate ...func(*config.Config)) *world {
	cfg := testutil.Config(t)
	for _, m := range mutate {
		m(&cfg)
	}
	a := testutil.NewApp(t, cfg)
	w := &world{a: a}
	w.admin = testutil.Org(t, a, "platform", auth.RolePlatformAdmin)
	w.reviewer = testutil.User(t, a, w.admin, auth.RolePlatformReviewer)
	w.sourcer = testutil.User(t, a, w.admin, auth.RolePlatformSourcer)
	w.firm = testutil.Org(t, a, "law_firm", auth.RoleCustomerAdmin)
	w.firmMember = testutil.User(t, a, w.firm, auth.RoleCustomerMember)
	w.other = testutil.Org(t, a, "law_firm", auth.RoleCustomerAdmin)
	w.owner = testutil.Org(t, a, "individual", auth.RoleCustomerAdmin)
	w.ward, w.mouza = testutil.Areas(t, a)
	return w
}

func kindOf(err error) apperr.Kind { return apperr.KindOf(err) }

var firstPage = page.Params{Limit: 100}

func (w *world) flat(t *testing.T, p *auth.Principal, assessee string) uuid.UUID {
	t.Helper()
	res, err := w.a.Properties.Create(context.Background(), p, property.CreateInput{
		Kind: "flat", Label: "Flat " + assessee, LocalityID: w.ward, IdentifierCode: "kmc_assessee_no", IdentifierValue: assessee})
	if err != nil {
		t.Fatal(err)
	}
	return res.ID
}

// sourced creates a fulfilled-style platform document for firm via a search request.
func (w *world) sourced(t *testing.T, unit uuid.UUID, requester *auth.Principal, system, ref, asOf, tag string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	req, err := w.a.Search.Create(ctx, requester, searchreq.CreateInput{PropertyUnitID: &unit})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.a.Search.StartSourcing(ctx, w.sourcer, req, unit, "certified_copy"); err != nil {
		t.Fatal(err)
	}
	d, _ := dates.Parse(asOf)
	upl := testutil.Upload(t, w.a, w.sourcer, tag+".pdf", testutil.PDF(tag))
	id, isNew, err := w.a.Documents.IngestSourced(ctx, w.sourcer, documents.SourcedInput{
		PropertyUnitID: unit, UploadID: upl, SourceSystem: system, Title: "Doc " + tag, RetrievalMethod: "certified_copy",
		SourceRecordRef: ref, RecordAsOf: d, SearchRequestID: &req,
	})
	if err != nil || !isNew {
		t.Fatal(err, isNew)
	}
	// Repeating the call (a retried request) returns the same document.
	again, isNew, err := w.a.Documents.IngestSourced(ctx, w.sourcer, documents.SourcedInput{
		PropertyUnitID: unit, UploadID: upl, SourceSystem: system, Title: "Doc " + tag, RetrievalMethod: "certified_copy",
		SourceRecordRef: ref, RecordAsOf: d, SearchRequestID: &req,
	})
	if err != nil || isNew || again != id {
		t.Fatalf("retried ingest: id=%v new=%v err=%v", again, isNew, err)
	}
	if err := w.a.Search.Close(ctx, w.sourcer, req, "fulfilled", "", nil); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestPropertyDedupeByIdentifier(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	first := w.flat(t, w.firm, "110999000001")
	// Same assessee number typed with Bengali digits by another customer.
	res, err := w.a.Properties.Create(ctx, w.other, property.CreateInput{
		Kind: "flat", Label: "their name for it", LocalityID: w.ward, IdentifierCode: "kmc_assessee_no", IdentifierValue: "১১০৯৯৯০০০০০১"})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Existed || res.ID != first {
		t.Fatalf("expected the existing property to be linked, got %+v", res)
	}
	// Concurrent creation of a new identifier: exactly one property.
	var wg sync.WaitGroup
	got := make(chan uuid.UUID, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := w.a.Properties.Create(ctx, w.firm, property.CreateInput{
				Kind: "plot", Label: "plot", LocalityID: w.mouza, IdentifierCode: "wb_lr_dag", IdentifierValue: "4242"})
			if err != nil {
				t.Error(err)
				return
			}
			got <- r.ID
		}()
	}
	wg.Wait()
	close(got)
	ids := map[uuid.UUID]bool{}
	for id := range got {
		ids[id] = true
	}
	if len(ids) != 1 {
		t.Fatalf("concurrent adds created %d properties, want 1", len(ids))
	}
	// Plot identifiers cannot go on flats and vice versa.
	if _, err := w.a.Properties.Create(ctx, w.firm, property.CreateInput{Kind: "flat", Label: "x", LocalityID: w.ward,
		IdentifierCode: "wb_lr_dag", IdentifierValue: "1"}); kindOf(err) != apperr.KindInvalid {
		t.Fatalf("dag on a flat: %v", err)
	}
}

func TestDocumentVisibilityAndUnlock(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	unit := w.flat(t, w.firm, "110999000002")
	doc := w.sourced(t, unit, w.firm, "kmc_assessment", "110999000002", "2024-03-31", "a")

	// The other firm cannot see it at all: not found, not forbidden.
	if _, err := w.a.Documents.Get(ctx, w.other, doc); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("other firm get: %v", err)
	}
	if _, err := w.a.Documents.Unlock(ctx, w.other, doc, "other-firm-key-1"); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("other firm unlock: %v", err)
	}
	// The requesting firm sees it, locked.
	d, err := w.a.Documents.Get(ctx, w.firmMember, doc)
	if err != nil || d.CanOpen() {
		t.Fatalf("firm should see it locked: %+v %v", d, err)
	}
	if _, err := w.a.Documents.Open(ctx, w.firmMember, doc, "download", ""); kindOf(err) != apperr.KindForbidden {
		t.Fatalf("download before unlock: %v", err)
	}

	// 20 concurrent unlocks with different keys: one entitlement, no error.
	var wg sync.WaitGroup
	entIDs := make(chan uuid.UUID, 20)
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			e, err := w.a.Documents.Unlock(ctx, w.firmMember, doc, fmt.Sprintf("concurrent-key-%02d", i))
			if err != nil {
				t.Error(err)
				return
			}
			entIDs <- *e.ID
		}(i)
	}
	wg.Wait()
	close(entIDs)
	distinct := map[uuid.UUID]bool{}
	for id := range entIDs {
		distinct[id] = true
	}
	var n int
	_ = w.a.Pool.QueryRow(ctx, `SELECT count(*) FROM portal.entitlement WHERE snapshot_id = $1`, doc).Scan(&n)
	if n != 1 || len(distinct) != 1 {
		t.Fatalf("entitlements = %d, distinct ids returned = %d; want 1 and 1", n, len(distinct))
	}
	// Entitlement belongs to the organisation: the admin can open it too.
	c, err := w.a.Documents.Open(ctx, w.firm, doc, "download", "test")
	if err != nil || !bytes.Equal(c.Bytes, testutil.PDF("a")) {
		t.Fatalf("open after unlock: %v", err)
	}
	var logs int
	_ = w.a.Pool.QueryRow(ctx, `SELECT count(*) FROM portal.access_log WHERE snapshot_id = $1`, doc).Scan(&logs)
	if logs != 1 {
		t.Fatalf("access log rows = %d, want 1", logs)
	}

	// Reusing an idempotency key for a different document is a conflict.
	var usedKey string
	_ = w.a.Pool.QueryRow(ctx, `SELECT idempotency_key FROM portal.entitlement WHERE snapshot_id = $1`, doc).Scan(&usedKey)
	doc2 := w.sourced(t, unit, w.firm, "cersai", "C-1", "2026-11-20", "b")
	if _, err := w.a.Documents.Unlock(ctx, w.firm, doc2, usedKey); kindOf(err) != apperr.KindConflict {
		t.Fatalf("key reuse: %v", err)
	}
}

func TestFreshnessUpdatesWaiting(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	unit := w.flat(t, w.firm, "110999000003")
	old := w.sourced(t, unit, w.firm, "kmc_assessment", "110999000003", "2024-03-31", "old")
	if _, err := w.a.Documents.Unlock(ctx, w.firm, old, "fresh-key-1"); err != nil {
		t.Fatal(err)
	}
	newer := w.sourced(t, unit, w.firm, "kmc_assessment", " 110999000003 ", "2026-10-01", "new")
	d, _ := w.a.Documents.Get(ctx, w.firm, old)
	if d.UpdatesWaiting != 1 || d.LatestAsOf.String() != "2026-10-01" {
		t.Fatalf("old copy: waiting=%d latest=%s", d.UpdatesWaiting, d.LatestAsOf)
	}
	if _, err := w.a.Documents.Unlock(ctx, w.firm, newer, "fresh-key-2"); err != nil {
		t.Fatal(err)
	}
	d, _ = w.a.Documents.Get(ctx, w.firm, old)
	if d.UpdatesWaiting != 0 {
		t.Fatalf("after unlocking the newer copy, waiting = %d", d.UpdatesWaiting)
	}
}

func TestCatalogSharingMode(t *testing.T) {
	w := setup(t, func(c *config.Config) { c.DocumentSharing = config.SharingCatalog })
	ctx := context.Background()
	unit := w.flat(t, w.firm, "110999000004")
	doc := w.sourced(t, unit, w.firm, "kmc_assessment", "110999000004", "2024-03-31", "cat")
	// another law firm sees catalog documents when sharing is on...
	if _, err := w.a.Documents.Get(ctx, w.other, doc); err != nil {
		t.Fatalf("law firm should see catalog doc with sharing on: %v", err)
	}
	// ...an individual does not (not in CATALOG_ORG_KINDS)
	if _, err := w.a.Documents.Get(ctx, w.owner, doc); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("individual should not see catalog doc: %v", err)
	}
}

func TestReviewFlow(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	unit := w.flat(t, w.owner, "110999000005")
	sub, err := w.a.Review.Create(ctx, w.owner, unit, "my papers")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.a.Review.Submit(ctx, w.owner, sub, ""); kindOf(err) != apperr.KindInvalid {
		t.Fatalf("submit without files: %v", err)
	}
	f, isNew, err := w.a.Review.AttachUpload(ctx, w.owner, sub, testutil.Upload(t, w.a, w.owner, "../../deed.pdf", testutil.PDF("upload")))
	if err != nil || !isNew {
		t.Fatal(err)
	}
	fid := f.ID
	if f.Filename != "deed.pdf" {
		t.Fatalf("filename should be cleaned, got %q", f.Filename)
	}
	if _, _, err := w.a.Review.AttachUpload(ctx, w.other, sub, testutil.Upload(t, w.a, w.other, "x.pdf", testutil.PDF("x"))); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("another org adding a file: %v", err)
	}
	if err := w.a.Review.Submit(ctx, w.owner, sub, ""); err != nil {
		t.Fatal(err)
	}
	// Before acceptance there is no document anywhere (I21).
	docs, _ := w.a.Documents.ForProperty(ctx, w.owner, unit, firstPage)
	if len(docs.Items) != 0 {
		t.Fatal("uploads must not become documents before review")
	}
	if _, _, err := w.a.Review.AttachUpload(ctx, w.owner, sub, testutil.Upload(t, w.a, w.owner, "late.pdf", testutil.PDF("late"))); kindOf(err) != apperr.KindConflict {
		t.Fatalf("adding files after submit: %v", err)
	}
	if err := w.a.Review.Claim(ctx, w.reviewer, sub); err != nil {
		t.Fatal(err)
	}
	if err := w.a.Review.Claim(ctx, w.reviewer, sub); kindOf(err) != apperr.KindConflict {
		t.Fatalf("double claim: %v", err)
	}
	asOf, _ := time.Parse(time.DateOnly, "2020-01-01")
	accept := review.Decision{Outcome: "accept", Files: []review.FileMeta{{FileID: fid, Title: "Customer copy of deed", RecordAsOf: asOf}}}
	if err := w.a.Review.Decide(ctx, w.owner, sub, accept); kindOf(err) != apperr.KindForbidden {
		t.Fatalf("customer deciding: %v", err)
	}
	if err := w.a.Review.Decide(ctx, w.sourcer, sub, accept); kindOf(err) != apperr.KindForbidden {
		t.Fatalf("sourcer deciding: %v", err)
	}
	if err := w.a.Review.Decide(ctx, w.reviewer, sub, accept); err != nil {
		t.Fatal(err)
	}
	docs, err = w.a.Documents.ForProperty(ctx, w.owner, unit, firstPage)
	if err != nil || len(docs.Items) != 1 || !docs.Items[0].Owned || docs.Items[0].Visibility != "private" || docs.Items[0].SourceSystem != "customer_document" {
		t.Fatalf("accepted upload should be one private document owned by the uploader: %+v %v", docs, err)
	}
	// other customers who list the same flat do not see the owner's upload
	if _, err := w.a.Properties.Create(ctx, w.other, property.CreateInput{Kind: "flat", Label: "same", LocalityID: w.ward,
		IdentifierCode: "kmc_assessee_no", IdentifierValue: "110999000005"}); err != nil {
		t.Fatal(err)
	}
	if d, _ := w.a.Documents.ForProperty(ctx, w.other, unit, firstPage); len(d.Items) != 0 {
		t.Fatal("a customer's upload leaked to another organisation")
	}
	// the state machine guards transitions in the database too
	if _, err := w.a.Pool.Exec(ctx, `UPDATE portal.submission SET status = 'draft' WHERE id = $1`, sub); err == nil {
		t.Fatal("accepted -> draft must be refused by the database")
	}
}

func TestCatalogGuardTrigger(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	unit := w.flat(t, w.firm, "110999000006")
	// I19: a customer's document can never be catalog, even via raw SQL.
	_, err := w.a.Pool.Exec(ctx, `
		INSERT INTO registry.source_snapshot (id, source_system_code, organisation_id, property_unit_id, title, retrieved_by,
		  retrieved_at, retrieval_method, record_as_of, object_key, content_sha256, size_bytes, media_type,
		  encryption_key_id, legal_basis, visibility, series_key)
		VALUES (gen_random_uuid(), 'kmc_assessment', $1, $2, 't', $3, now(), 'certified_copy', '2024-01-01', 'obj/x',
		  digest('a','sha256'), 1, 'application/pdf', 'k', 'public_record', 'catalog', digest('b','sha256'))`,
		w.firm.OrgID, unit, w.firm.ActorID)
	if err == nil || !contains(err.Error(), "catalog") {
		t.Fatalf("customer catalog insert should fail: %v", err)
	}
}

func contains(s, sub string) bool { return bytes.Contains([]byte(s), []byte(sub)) }

func TestSearchRequestRules(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	req, err := w.a.Search.Create(ctx, w.firm, searchreq.CreateInput{AddressText: "somewhere", Priority: "express"})
	if err != nil {
		t.Fatal(err)
	}
	r, _ := w.a.Search.Get(ctx, w.firm, req)
	if time.Until(r.DueAt) > 4*24*time.Hour {
		t.Fatal("express requests get the shorter due date")
	}
	if _, err := w.a.Search.Get(ctx, w.other, req); kindOf(err) != apperr.KindNotFound {
		t.Fatal("other orgs cannot see a request")
	}
	if err := w.a.Search.StartSourcing(ctx, w.firm, req, uuid.New(), "rti"); kindOf(err) != apperr.KindForbidden {
		t.Fatal("customers cannot work requests")
	}
	unit := w.flat(t, w.admin, "110999000007") // curated by staff: not on anyone's list
	if err := w.a.Search.StartSourcing(ctx, w.sourcer, req, unit, "paid_agent"); kindOf(err) != apperr.KindInvalid {
		t.Fatal("unlawful routes are refused")
	}
	if err := w.a.Search.StartSourcing(ctx, w.sourcer, req, unit, "rti"); err != nil {
		t.Fatal(err)
	}
	if err := w.a.Search.Close(ctx, w.sourcer, req, "fulfilled", "", nil); kindOf(err) != apperr.KindInvalid {
		t.Fatal("fulfilled requires at least one document")
	}
	if err := w.a.Search.Close(ctx, w.sourcer, req, "not_found", "", nil); kindOf(err) != apperr.KindInvalid {
		t.Fatal("not_found requires a note")
	}
	if err := w.a.Search.Close(ctx, w.sourcer, req, "not_found", "Not found in KMC assessment as of 2026-12-08", nil); err != nil {
		t.Fatal(err)
	}
	// starting sourcing put the property on the requester's list
	if _, err := w.a.Properties.Get(ctx, w.firm, unit); err != nil {
		t.Fatalf("matched property should now be on the firm's list: %v", err)
	}
}

// A document row changed behind the ledger (here by an owner bypassing the
// immutability trigger) is caught by the re-hash, though the chain itself
// still verifies.
func TestIntegrityCatchesEditedRows(t *testing.T) {
	w := setup(t)
	ctx := context.Background()
	unit := w.flat(t, w.firm, "110999000099")
	doc := w.sourced(t, unit, w.firm, "kmc_assessment", "110999000099", "2024-03-31", "tamper")
	rep, err := integrity.Run(ctx, w.a.Pool)
	if err != nil || !rep.Intact || rep.Snapshots.Checked != 1 {
		t.Fatalf("before: %+v %v", rep, err)
	}
	err = db.InTx(ctx, w.a.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE registry.source_snapshot SET record_as_of = '2025-03-31' WHERE id = $1`, doc)
		return err
	})
	if err != nil {
		t.Skipf("cannot bypass triggers as this role: %v", err)
	}
	rep, err = integrity.Run(ctx, w.a.Pool)
	if err != nil || rep.Intact || rep.Go.FirstBadSeq != nil || len(rep.Snapshots.Mismatched) != 1 || rep.Snapshots.Mismatched[0] != doc {
		t.Fatalf("after edit: %+v %v", rep, err)
	}
}
