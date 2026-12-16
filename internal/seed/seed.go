// Package seed loads clearly fictional demo data: two sample properties (a
// Kolkata flat and a rural plot), demo organisations and users, documents
// with history, one fulfilled and one open search request, and one upload
// waiting for review. It drives the real services, so seeding also exercises
// the code paths the demo will show.
package seed

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/documents"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/dates"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/searchreq"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/upload"
)

// User is a seeded member. Subject is a placeholder identity-provider
// subject: no real account signs in as it. To use a seeded membership with
// a real sign-in, point the actor at your own subject (see README) or use
// cmd/ctl grant-platform-admin.
type User struct {
	Subject, Email, Name, Role, Org string
}

// Users created by the seed.
var Users = []User{
	{"seed-platform-admin", "admin@demo.invalid", "Platform Admin (demo)", "platform_admin", "PLATFORM"},
	{"seed-reviewer", "reviewer@demo.invalid", "Reviewer (demo)", "platform_reviewer", "PLATFORM"},
	{"seed-records", "records@demo.invalid", "Records Team (demo)", "platform_sourcer", "PLATFORM"},
	{"seed-advocate", "advocate@demo.invalid", "Advocate (demo)", "customer_admin", "DEMO_CHAMBERS"},
	{"seed-associate", "associate@demo.invalid", "Associate (demo)", "customer_member", "DEMO_CHAMBERS"},
	{"seed-owner", "owner@demo.invalid", "Owner (demo)", "customer_admin", "DEMO_OWNER"},
	{"seed-other-firm", "otherfirm@demo.invalid", "Other Firm Advocate (demo)", "customer_admin", "OTHER_FIRM"},
}

// ErrIncomplete is returned when demo organisations exist but the seed never
// recorded completion: another instance is still seeding, or an earlier seed
// failed part-way and the demo database needs a reset.
var ErrIncomplete = errors.New("seed: demo data exists but the seed did not complete (still running elsewhere, or reset the demo database)")

// ErrProduction is returned when asked to seed a production database.
var ErrProduction = errors.New("seed: refusing to load demo data into a production environment")

// Run seeds the database. It is a no-op if the platform organisation exists
// and refuses production outright: demo data in a live registry would be
// indistinguishable from real records to anyone reading the ledger.
func Run(ctx context.Context, a *app.App) (bool, error) {
	if a.Cfg.IsProduction() {
		return false, ErrProduction
	}
	var exists, completed bool
	if err := a.Pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM registry.organisation WHERE kind = 'platform'),
	                                       EXISTS (SELECT 1 FROM registry.demo_seed)`).Scan(&exists, &completed); err != nil {
		return false, err
	}
	switch {
	case completed:
		return false, nil
	case exists:
		// Either another cold start is part-way through the story, or an
		// earlier one failed after the base committed. The story is not
		// idempotent, so do not retry it here: report it.
		return false, ErrIncomplete
	}
	if err := base(ctx, a); err != nil {
		return false, fmt.Errorf("seed base: %w", err)
	}
	if err := story(ctx, a); err != nil {
		return false, fmt.Errorf("seed story: %w", err)
	}
	if _, err := a.Pool.Exec(ctx, `INSERT INTO registry.demo_seed DEFAULT VALUES`); err != nil {
		return false, fmt.Errorf("seed marker: %w", err)
	}
	return true, nil
}

func base(ctx context.Context, a *app.App) error {
	return db.InTx(ctx, a.Pool, func(tx pgx.Tx) error {
		orgs := []struct{ code, kind, name string }{
			{"PLATFORM", "platform", "Platform team (demo)"},
			{"DEMO_CHAMBERS", "law_firm", "Demo Chambers (fictional law firm)"},
			{"DEMO_OWNER", "individual", "Owner (demo)"},
			{"OTHER_FIRM", "law_firm", "Other Firm (fictional)"},
		}
		orgID := map[string]uuid.UUID{}
		for _, o := range orgs {
			id := ids.New()
			if _, err := tx.Exec(ctx, `INSERT INTO registry.organisation (id, kind, legal_name, short_code) VALUES ($1,$2,$3,$4)`,
				id, o.kind, o.name, o.code); err != nil {
				return err
			}
			orgID[o.code] = id
		}
		for _, u := range Users {
			party := ids.New()
			if _, err := tx.Exec(ctx, `INSERT INTO pii.party (id, kind, display_name, name_normalised, contact_email)
			                            VALUES ($1,'individual',$2,upper($2),$3)`, party, u.Name, u.Email); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO registry.actor (id, organisation_id, kind, role, external_subject, party_id)
			                            VALUES ($1,$2,'user',$3,$4,$5)`, ids.New(), orgID[u.Org], u.Role, u.Subject, party); err != nil {
				return fmt.Errorf("user %s: %w", u.Subject, err)
			}
		}
		// Fictional localities under real districts.
		var kolkata, s24 uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT id FROM registry.admin_area WHERE level='district' AND name='Kolkata'`).Scan(&kolkata); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM registry.admin_area WHERE level='district' AND name='South 24 Parganas'`).Scan(&s24); err != nil {
			return err
		}
		kmc := ids.New()
		_, err := tx.Exec(ctx, `
			INSERT INTO registry.admin_area (id, parent_id, level, name) VALUES ($1, $2, 'municipality', 'Kolkata Municipal Corporation');
			`, kmc, kolkata)
		if err != nil {
			return err
		}
		block := ids.New()
		_, err = tx.Exec(ctx, `
			INSERT INTO registry.admin_area (parent_id, level, name) VALUES ($1, 'ward', 'Ward 999 (sample)');`, kmc)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO registry.admin_area (id, parent_id, level, name) VALUES ($1, $2, 'block', 'Sample Block (fictional)')`, block, s24); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO registry.admin_area (parent_id, level, name, jl_no) VALUES ($1, 'mouza', 'Kalpanagar (fictional)', '999')`, block)
		return err
	})
}

// principalFor resolves a seeded member the way a request would.
func principalFor(ctx context.Context, a *app.App, subject string) (*auth.Principal, error) {
	return a.Resolver.Member(ctx, &auth.Identity{Subject: subject, AAL: "aal2"})
}

// stage uploads bytes through the upload service, as a client would.
func stage(ctx context.Context, a *app.App, p *auth.Principal, filename string, data []byte) (uuid.UUID, error) {
	u, err := a.Uploads.Create(ctx, p, upload.CreateInput{Filename: filename, Size: int64(len(data))})
	if err != nil {
		return uuid.Nil, err
	}
	for n := 1; n <= u.PartCount; n++ {
		lo := (n - 1) * upload.PartSize
		hi := min(lo+upload.PartSize, len(data))
		if _, err := a.Uploads.PutPart(ctx, p, u.ID, n, bytes.NewReader(data[lo:hi])); err != nil {
			return uuid.Nil, err
		}
	}
	if _, err := a.Uploads.Complete(ctx, p, u.ID); err != nil {
		return uuid.Nil, err
	}
	return u.ID, nil
}

func date(s string) dates.Date {
	d, err := dates.Parse(s)
	if err != nil {
		panic(err)
	}
	return d
}

func story(ctx context.Context, a *app.App) error {
	admin, err := principalFor(ctx, a, "seed-platform-admin")
	if err != nil {
		return err
	}
	records, err := principalFor(ctx, a, "seed-records")
	if err != nil {
		return err
	}
	firm, err := principalFor(ctx, a, "seed-advocate")
	if err != nil {
		return err
	}
	owner, err := principalFor(ctx, a, "seed-owner")
	if err != nil {
		return err
	}

	var ward, mouza uuid.UUID
	if err := a.Pool.QueryRow(ctx, `SELECT id FROM registry.admin_area WHERE name = 'Ward 999 (sample)'`).Scan(&ward); err != nil {
		return err
	}
	if err := a.Pool.QueryRow(ctx, `SELECT id FROM registry.admin_area WHERE name = 'Kalpanagar (fictional)'`).Scan(&mouza); err != nil {
		return err
	}

	// ---- Property 1: a Kolkata flat inside a building
	flat, err := curatedFlat(ctx, a, admin, ward)
	if err != nil {
		return err
	}
	// ---- Property 2: a rural plot with an RS -> LR dag renumbering
	plot, err := curatedPlot(ctx, a, admin, mouza)
	if err != nil {
		return err
	}

	// The firm asks for records on both; the records team sources them.
	for _, unit := range []uuid.UUID{flat, plot} {
		if _, err := a.Pool.Exec(ctx, `INSERT INTO portal.account_property (organisation_id, property_unit_id, relation, added_by)
		                               VALUES ($1,$2,'client_file',$3) ON CONFLICT DO NOTHING`, firm.OrgID, unit, firm.ActorID); err != nil {
			return err
		}
	}
	flatReq, err := a.Search.Create(ctx, firm, searchreq.CreateInput{PropertyUnitID: &flat, Priority: "express"})
	if err != nil {
		return err
	}
	if err := a.Search.StartSourcing(ctx, records, flatReq, flat, "certified_copy"); err != nil {
		return err
	}
	type src struct {
		system, title, ref, asOf string
		lines                    []string
	}
	flatDocs := []src{
		{"wb_enathikaran_deed", "Certified copy of sale deed I-0999 of 2019 (sample)", "I-0999/2019", "2019-06-14",
			[]string{"Registry office: ARA-II, Kolkata (sample)", "Deed no: I-0999 of 2019", "Property: Flat 4B, 4th floor, Tower 2, Sample Heights",
				"Premises: 99Z Sample Road, Ward 999 (sample)", "Carpet area: 1,150 sq ft", "Seller: SAMPLE SELLER A   Buyer: SAMPLE BUYER B"}},
		{"kmc_assessment", "KMC assessment record, 2024 (sample)", "110999000001", "2024-03-31",
			[]string{"Assessee no: 110999000001", "Premises: 99Z Sample Road, Flat 4B", "Annual value: Rs 12,000 (sample)", "Assessed in the name of: SAMPLE SELLER A"}},
		{"kmc_assessment", "KMC assessment record, 2026 (sample)", "110999000001", "2026-10-01",
			[]string{"Assessee no: 110999000001", "Premises: 99Z Sample Road, Flat 4B", "Annual value: Rs 13,200 (sample)", "Assessed in the name of: SAMPLE BUYER B"}},
		{"kmc_mutation", "KMC mutation certificate (sample)", "MUT/999/2020", "2020-02-10",
			[]string{"Mutation no: MUT/999/2020", "Mutated in favour of: SAMPLE BUYER B", "Area recorded: 1,250 sq ft"}},
		{"cersai", "CERSAI charge search result (sample)", "CERSAI-SAMPLE-0001", "2026-11-20",
			[]string{"Search on: 99Z Sample Road, Flat 4B", "Result: 1 security interest registered (sample)", "Secured creditor: SAMPLE BANK LTD"}},
	}
	var deedID, kmc2024 uuid.UUID
	for i, d := range flatDocs {
		upl, err := stage(ctx, a, records, d.ref+".pdf", samplePDF(d.title, d.lines))
		if err != nil {
			return fmt.Errorf("%s: %w", d.title, err)
		}
		id, _, err := a.Documents.IngestSourced(ctx, records, documents.SourcedInput{
			PropertyUnitID: flat, UploadID: upl, SourceSystem: d.system, Title: d.title, RetrievalMethod: "certified_copy",
			SourceRecordRef: d.ref, RecordAsOf: date(d.asOf), SearchRequestID: &flatReq,
		})
		if err != nil {
			return fmt.Errorf("%s: %w", d.title, err)
		}
		switch i {
		case 0:
			deedID = id
		case 1:
			kmc2024 = id
		}
	}
	cost := int64(1500000) // Rs 15,000 in paise, sample
	if err := a.Search.Close(ctx, records, flatReq, "fulfilled", "Certified copies obtained (sample).", &cost); err != nil {
		return err
	}
	// The firm unlocked the deed and the 2024 assessment, so the 2026
	// assessment shows as "1 update waiting" on the older copy.
	for _, id := range []uuid.UUID{deedID, kmc2024} {
		if _, err := a.Documents.Unlock(ctx, firm, id, "seed-"+id.String()); err != nil {
			return err
		}
	}

	plotReq, err := a.Search.Create(ctx, firm, searchreq.CreateInput{PropertyUnitID: &plot, Priority: "standard",
		LandDetails: "Mouza Kalpanagar (fictional), JL 999, LR dag 9999, khatian 4321"})
	if err != nil {
		return err
	}
	if err := a.Search.StartSourcing(ctx, records, plotReq, plot, "certified_copy"); err != nil {
		return err
	}
	plotDocs := []src{
		{"wb_banglarbhumi_ror", "Record of rights, khatian 4321 (sample)", "KH-4321", "2025-08-01",
			[]string{"Mouza: Kalpanagar (fictional), JL no 999", "LR dag no: 9999 (RS dag 777)", "Khatian no: 4321",
				"Land classification: Sali", "Area: 33 decimal", "Recorded holder: SAMPLE HOLDER C"}},
		{"wb_enathikaran_deed", "Certified copy of conveyance deed I-0555 of 2018 (sample)", "I-0555/2018", "2018-01-22",
			[]string{"Registry office: ADSR Sample (fictional)", "Deed no: I-0555 of 2018", "LR dag 9999, mouza Kalpanagar",
				"Area conveyed: 30 decimal", "Purchaser: SAMPLE HOLDER C"}},
	}
	for _, d := range plotDocs {
		upl, err := stage(ctx, a, records, d.ref+".pdf", samplePDF(d.title, d.lines))
		if err != nil {
			return fmt.Errorf("%s: %w", d.title, err)
		}
		if _, _, err := a.Documents.IngestSourced(ctx, records, documents.SourcedInput{
			PropertyUnitID: plot, UploadID: upl, SourceSystem: d.system, Title: d.title, RetrievalMethod: "certified_copy",
			SourceRecordRef: d.ref, RecordAsOf: date(d.asOf), SearchRequestID: &plotReq,
		}); err != nil {
			return fmt.Errorf("%s: %w", d.title, err)
		}
	}
	// left in 'sourcing' so the records team page has live work

	// An owner adds the plot themselves (matched by LR dag, so no duplicate)
	// and uploads a document that waits in the review queue.
	res, err := a.Properties.Create(ctx, owner, propertyInput("plot", "My land at Kalpanagar", mouza, "wb_lr_dag", "৯৯৯৯"))
	if err != nil {
		return err
	}
	if !res.Existed || res.ID != plot {
		return errors.New("seed: owner's plot should have matched the curated plot by LR dag")
	}
	sub, err := a.Review.Create(ctx, owner, plot, "Mutation papers I hold for this plot.")
	if err != nil {
		return err
	}
	upl, err := stage(ctx, a, owner, "mutation-order.pdf", samplePDF("BL&LRO mutation order (sample)",
		[]string{"Mutation case no: 999/2019 (sample)", "LR dag 9999, khatian 4321", "Mutated in favour of: SAMPLE HOLDER C"}))
	if err != nil {
		return err
	}
	if _, _, err := a.Review.AttachUpload(ctx, owner, sub, upl); err != nil {
		return err
	}
	if err := a.Review.Submit(ctx, owner, sub, ""); err != nil {
		return err
	}
	// And an open request from the firm with only an address, for the queue.
	_, err = a.Search.Create(ctx, firm, searchreq.CreateInput{
		AddressText: "Flat 2A, 12 Example Lane, Kolkata (fictional)", Priority: "standard"})
	return err
}
