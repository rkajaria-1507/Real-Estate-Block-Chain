package integration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	dbmig "github.com/rkajaria-1507/real-estate-block-chain/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/billing"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpapi"
	proofpkg "github.com/rkajaria-1507/real-estate-block-chain/internal/proof"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/seed"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/testutil"
)

const cronSecret = "cron-secret-for-tests-0123456789abcdef" // gitleaks:allow (test-only bearer token)

type docItem struct {
	ID            string `json:"id"`
	Unlocked      bool   `json:"unlocked"`
	Owned         bool   `json:"owned"`
	ContentSHA256 string `json:"contentSha256"`
}

type docPage struct {
	Items      []docItem `json:"items"`
	NextCursor *string   `json:"nextCursor"`
}

func tokenFor(subject string, aal string, email string) string {
	return testutil.Provider().Token(subject, testutil.TokenOpts{AAL: aal, Email: email})
}

// The seed drives every service; running it is itself an end-to-end test.
// Then the whole HTTP surface is exercised through the contract checker.
func TestSeedAndHTTPSurface(t *testing.T) {
	cfg := testutil.Config(t)
	cfg.CronSecret = cronSecret
	// Payments through the no-money stub so the billing endpoints are covered;
	// the unlock policy stays free for the rest of the surface.
	cfg.PaymentProvider, cfg.PaymentWebhookSecret = "stub", stubSecret
	a := testutil.NewApp(t, cfg)
	ctx := context.Background()
	done, err := seed.Run(ctx, a)
	if err != nil || !done {
		t.Fatalf("seed: done=%v err=%v", done, err)
	}
	if again, err := seed.Run(ctx, a); err != nil || again {
		t.Fatalf("seed must be idempotent: %v %v", again, err)
	}
	// Demo organisations without the completion marker: a partial seed must
	// be reported, not silently skipped.
	if _, err := a.Pool.Exec(ctx, `DELETE FROM registry.demo_seed`); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Run(ctx, a); !errors.Is(err, seed.ErrIncomplete) {
		t.Fatalf("partial seed: err = %v, want ErrIncomplete", err)
	}
	if _, err := a.Pool.Exec(ctx, `INSERT INTO registry.demo_seed DEFAULT VALUES`); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler(httpapi.New(a).Routes()))
	defer srv.Close()
	cl := newClient(t, srv)

	associate := tokenFor("seed-associate", "aal1", "associate@demo.invalid") // members need no second factor
	advocate := tokenFor("seed-advocate", "aal2", "advocate@demo.invalid")
	other := tokenFor("seed-other-firm", "aal2", "otherfirm@demo.invalid")
	admin := tokenFor("seed-platform-admin", "aal2", "admin@demo.invalid")
	owner := tokenFor("seed-owner", "aal2", "owner@demo.invalid")
	reviewer := tokenFor("seed-reviewer", "aal2", "reviewer@demo.invalid")

	t.Run("authentication", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		res := cl.problem(call{method: "GET", path: "/documents"}, 401, "unauthenticated")
		for k, v := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Cache-Control": "no-store"} {
			if res.Header.Get(k) != v {
				t.Errorf("%s = %q, want %q", k, res.Header.Get(k), v)
			}
		}
		if !strings.Contains(res.Header.Get("Content-Security-Policy"), "default-src 'none'") {
			t.Error("API responses must carry a deny-all CSP")
		}
		if res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Error("the API must not send CORS headers")
		}
		cl.problem(call{method: "GET", path: "/documents", token: "not.a.jwt"}, 401, "invalid_token")
		cl.problem(call{method: "GET", path: "/me", token: tokenFor("seed-platform-admin", "aal1", "")}, 403, "mfa_required")
		cl.problem(call{method: "GET", path: "/me", token: tokenFor("seed-advocate", "aal1", "")}, 403, "mfa_required")
		cl.problem(call{method: "GET", path: "/me", token: tokenFor("no-such-subject", "aal2", "")}, 403, "no_membership")
		// A request id from the caller is echoed when well formed.
		res, _ = cl.do(call{method: "GET", path: "/me", token: associate, header: map[string]string{"X-Request-ID": "trace-abc-12345"}})
		if res.Header.Get("X-Request-ID") != "trace-abc-12345" {
			t.Errorf("X-Request-ID not echoed: %q", res.Header.Get("X-Request-ID"))
		}
		var me struct {
			Role        string `json:"role"`
			IsStaff     bool   `json:"isStaff"`
			MFARequired bool   `json:"mfaRequired"`
			AAL         string `json:"aal"`
		}
		cl.json(call{method: "GET", path: "/me", token: associate}, 200, &me)
		if me.Role != "customer_member" || me.IsStaff || me.MFARequired || me.AAL != "aal1" {
			t.Fatalf("me = %+v", me)
		}
		cl.json(call{method: "GET", path: "/me", token: admin}, 200, &me)
		if !me.IsStaff || !me.MFARequired || me.AAL != "aal2" {
			t.Fatalf("admin me = %+v", me)
		}
		cl.problem(call{method: "GET", path: "/no/such/thing", token: associate, offSpec: true}, 404, "not_found")
	})

	var docs []docItem
	t.Run("documents and pagination", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		path := "/documents?limit=3"
		seen := map[string]bool{}
		for {
			var pg docPage
			cl.json(call{method: "GET", path: path, token: associate}, 200, &pg)
			if len(pg.Items) > 3 {
				t.Fatalf("page has %d items, limit 3", len(pg.Items))
			}
			for _, d := range pg.Items {
				if seen[d.ID] {
					t.Fatalf("document %s on two pages", d.ID)
				}
				seen[d.ID] = true
				docs = append(docs, d)
			}
			if pg.NextCursor == nil {
				break
			}
			path = "/documents?limit=3&cursor=" + *pg.NextCursor
		}
		if len(docs) != 7 {
			t.Fatalf("firm should see 7 documents, saw %d", len(docs))
		}
		cl.problem(call{method: "GET", path: "/documents?limit=1000", token: associate, malformed: true}, 400, "bad_request")
		cl.problem(call{method: "GET", path: "/documents?cursor=garbage", token: associate}, 400, "bad_request")
		cl.problem(call{method: "GET", path: "/documents/not-a-uuid", token: associate}, 404, "not_found")
		cl.problem(call{method: "GET", path: "/documents/" + docs[0].ID, token: other}, 404, "not_found")
		var detail struct {
			CanOpen   bool `json:"canOpen"`
			Integrity struct {
				ContentSHA256 string `json:"contentSha256"`
				LedgerEntry   *struct {
					Seq int64 `json:"seq"`
				} `json:"ledgerEntry"`
			} `json:"integrity"`
		}
		cl.json(call{method: "GET", path: "/documents/" + docs[0].ID, token: associate}, 200, &detail)
		if detail.Integrity.LedgerEntry == nil || detail.Integrity.ContentSHA256 != docs[0].ContentSHA256 {
			t.Fatalf("integrity panel incomplete: %+v", detail)
		}
	})

	t.Run("unlock and download", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		var locked *docItem
		for i := range docs {
			if !docs[i].Unlocked && !docs[i].Owned {
				locked = &docs[i]
				break
			}
		}
		if locked == nil {
			t.Fatal("seed should leave some documents locked")
		}
		p := "/documents/" + locked.ID
		cl.problem(call{method: "GET", path: p + "/download", token: associate}, 403, "forbidden")
		cl.problem(call{method: "POST", path: p + "/unlock", token: associate, malformed: true}, 422, "idempotency_key_required")
		var q struct {
			Allowed bool `json:"allowed"`
		}
		cl.json(call{method: "GET", path: p + "/quote", token: associate}, 200, &q)
		if !q.Allowed {
			t.Fatal("free policy should allow unlocking")
		}
		key := map[string]string{"Idempotency-Key": "unlock-" + locked.ID}
		cl.json(call{method: "POST", path: p + "/unlock", token: associate, header: key}, 201, nil)
		cl.json(call{method: "POST", path: p + "/unlock", token: associate, header: key}, 200, nil)
		res, body := cl.do(call{method: "GET", path: p + "/download?purpose=loan+file+check", token: advocate})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("download = %d", res.StatusCode)
		}
		sum := sha256.Sum256(body)
		if hex.EncodeToString(sum[:]) != locked.ContentSHA256 || res.Header.Get("X-Content-SHA256") != locked.ContentSHA256 {
			t.Fatal("downloaded bytes do not match the recorded fingerprint")
		}
		if !strings.HasPrefix(res.Header.Get("Content-Disposition"), "attachment;") || res.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("download headers: %v", res.Header)
		}
		var log struct {
			Items []struct {
				Action string `json:"action"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: p + "/access-log", token: advocate}, 200, &log)
		if len(log.Items) != 1 || log.Items[0].Action != "download" {
			t.Fatalf("access log = %+v", log)
		}
	})

	t.Run("dashboard", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		var cust struct {
			Scope    string `json:"scope"`
			Customer struct {
				Properties int `json:"properties"`
				Documents  int `json:"documents"`
			} `json:"customer"`
		}
		cl.json(call{method: "GET", path: "/dashboard/summary", token: associate}, 200, &cust)
		if cust.Scope != "customer" || cust.Customer.Documents != 7 || cust.Customer.Properties != 2 {
			t.Fatalf("customer dashboard = %+v", cust)
		}
		var staff struct {
			Scope string `json:"scope"`
			Staff struct {
				ReviewQueue struct {
					Depth int `json:"depth"`
				} `json:"reviewQueue"`
				Ledger struct {
					HeadSeq int64 `json:"headSeq"`
				} `json:"ledger"`
			} `json:"staff"`
		}
		cl.json(call{method: "GET", path: "/dashboard/summary", token: reviewer}, 200, &staff)
		if staff.Scope != "staff" || staff.Staff.ReviewQueue.Depth != 1 || staff.Staff.Ledger.HeadSeq == 0 {
			t.Fatalf("staff dashboard = %+v", staff)
		}
	})

	t.Run("ledger and public check", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		cl.problem(call{method: "GET", path: "/ledger/head", token: associate}, 403, "forbidden")
		var verify struct {
			Intact bool `json:"intact"`
		}
		cl.json(call{method: "GET", path: "/ledger/verify", token: admin}, 200, &verify)
		if !verify.Intact {
			t.Fatal("ledger should verify after seeding")
		}
		var entries struct {
			Items []struct {
				Seq int64 `json:"seq"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: "/ledger/entries?entityType=source_snapshot&limit=2", token: admin}, 200, &entries)
		if len(entries.Items) != 2 || entries.Items[0].Seq <= entries.Items[1].Seq {
			t.Fatalf("entries newest first: %+v", entries)
		}
		seq := fmt.Sprint(entries.Items[0].Seq)
		cl.json(call{method: "GET", path: "/ledger/entries/" + seq, token: admin}, 200, nil)
		cl.problem(call{method: "GET", path: "/ledger/entries/" + seq + "/proof", token: admin}, 404, "not_anchored")

		var check struct {
			Found     bool `json:"found"`
			Anchoring *struct {
				Status string `json:"status"`
			} `json:"anchoring"`
		}
		cl.json(call{method: "POST", path: "/public/check", body: map[string]string{"sha256": docs[0].ContentSHA256}}, 200, &check)
		if !check.Found || check.Anchoring == nil || check.Anchoring.Status != "pending" {
			t.Fatalf("check before anchoring = %+v", check)
		}
		cl.problem(call{method: "POST", path: "/public/check", body: map[string]string{"sha256": "XYZ"}, malformed: true}, 422, "validation_failed")
		cl.problem(call{method: "POST", path: "/public/check", body: `{"sha256":"` + strings.Repeat("0", 64) + `","x":1}`, malformed: true}, 400, "bad_request")

		// Anchor, as the cron job would.
		cl.json(call{method: "GET", path: "/ledger/checkpoints", token: admin}, 200, nil)
		res, _ := cl.do(call{method: "GET", path: "/internal/cron/anchor"})
		if res.StatusCode != http.StatusNotFound {
			t.Fatalf("cron without the secret must look absent, got %d", res.StatusCode)
		}
		res, _ = cl.do(call{method: "GET", path: "/internal/cron/anchor", header: map[string]string{"Authorization": "Bearer " + cronSecret}})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("cron anchor = %d", res.StatusCode)
		}
		var proof struct {
			Inclusion struct {
				AuditPath []string `json:"auditPath"`
			} `json:"inclusion"`
		}
		cl.json(call{method: "GET", path: "/ledger/entries/" + seq + "/proof", token: admin}, 200, &proof)

		// The document's portable bundle verifies offline against the
		// published keys and the downloaded bytes.
		docPath := "/documents/" + docs[0].ID
		cl.problem(call{method: "GET", path: docPath + "/proof", token: other}, 404, "not_found")
		var bundleRaw json.RawMessage
		cl.json(call{method: "GET", path: docPath + "/proof", token: admin}, 200, &bundleRaw)
		res, file := cl.do(call{method: "GET", path: docPath + "/download", token: admin})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("download for proof = %d", res.StatusCode)
		}
		res, keysRaw := cl.do(call{method: "GET", path: "/.well-known/ledger-keys.json"})
		if res.StatusCode != http.StatusOK || res.Header.Get("Access-Control-Allow-Origin") != "*" {
			t.Fatalf("ledger keys = %d %v", res.StatusCode, res.Header)
		}
		var keys proofpkg.LedgerKeys
		if err := json.Unmarshal(keysRaw, &keys); err != nil || len(keys.Keys) != 1 || keys.Keys[0].JWK.Crv != "P-256" {
			t.Fatalf("ledger keys = %s (%v)", keysRaw, err)
		}
		b, err := proofpkg.ParseBundle(bundleRaw)
		if err != nil {
			t.Fatal(err)
		}
		rep := proofpkg.Verify(context.Background(), b, proofpkg.VerifyOptions{File: file, Keys: &keys})
		for _, st := range rep.Steps {
			want := proofpkg.Pass
			if st.N >= 6 {
				want = proofpkg.Skip // the simulated witness proves nothing
			}
			if st.Result != want {
				t.Errorf("bundle step %d %s = %s (%s)", st.N, st.Name, st.Result, st.Detail)
			}
		}
		if rep := proofpkg.Verify(context.Background(), b, proofpkg.VerifyOptions{File: []byte("another file"), Keys: &keys}); !rep.Failed() {
			t.Fatal("a different file must fail step 1")
		}
		cl.json(call{method: "POST", path: "/public/check", body: map[string]string{"sha256": docs[0].ContentSHA256}}, 200, &check)
		if check.Anchoring == nil || check.Anchoring.Status != "anchored" {
			t.Fatalf("check after anchoring = %+v", check)
		}
		cl.json(call{method: "POST", path: "/public/check", body: map[string]string{"sha256": strings.Repeat("ab", 32)}}, 200, &check)
		if check.Found {
			t.Fatal("unknown bytes must not be found")
		}
		var head struct {
			Seq             int64  `json:"seq"`
			LastAnchoredSeq *int64 `json:"lastAnchoredSeq"`
		}
		cl.json(call{method: "GET", path: "/public/ledger/head"}, 200, &head)
		if head.LastAnchoredSeq == nil || *head.LastAnchoredSeq != head.Seq {
			t.Fatalf("public head = %+v", head)
		}
		res, _ = cl.do(call{method: "GET", path: "/internal/cron/verify", header: map[string]string{"Authorization": "Bearer " + cronSecret}})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("cron verify = %d", res.StatusCode)
		}
		res, _ = cl.do(call{method: "GET", path: "/internal/cron/sweep", header: map[string]string{"Authorization": "Bearer " + cronSecret}})
		if res.StatusCode != http.StatusOK {
			t.Fatalf("cron sweep = %d", res.StatusCode)
		}
	})

	t.Run("upload, submit and review", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		// 5 MiB + a bit: two parts.
		data := append(testutil.PDF("big upload"), make([]byte, 5<<20)...)
		sum := sha256.Sum256(data)
		var u struct {
			ID        string `json:"id"`
			PartSize  int    `json:"partSize"`
			PartCount int    `json:"partCount"`
			Status    string `json:"status"`
		}
		cl.json(call{method: "POST", path: "/uploads", token: owner, body: map[string]any{
			"filename": "Mutation order.pdf", "size": len(data), "sha256": hex.EncodeToString(sum[:])}}, 201, &u)
		if u.PartCount != 2 {
			t.Fatalf("upload = %+v", u)
		}
		part := func(n int) []byte { return data[(n-1)*u.PartSize : min(n*u.PartSize, len(data))] }
		res, _ := cl.do(call{method: "PUT", path: "/uploads/" + u.ID + "/parts/1", token: owner, body: string(part(1)[:10]), malformed: true})
		if res.StatusCode != http.StatusUnsupportedMediaType {
			t.Fatalf("part as JSON = %d, want 415", res.StatusCode)
		}
		cl.problem(call{method: "POST", path: "/uploads/" + u.ID + "/complete", token: owner}, 409, "upload_incomplete")
		cl.json(call{method: "PUT", path: "/uploads/" + u.ID + "/parts/2", token: owner, body: part(2)}, 200, nil)
		cl.json(call{method: "PUT", path: "/uploads/" + u.ID + "/parts/1", token: owner, body: part(1)}, 200, nil)
		cl.problem(call{method: "GET", path: "/uploads/" + u.ID, token: advocate}, 404, "not_found") // owner-scoped
		cl.json(call{method: "POST", path: "/uploads/" + u.ID + "/complete", token: owner}, 200, &u)
		if u.Status != "completed" {
			t.Fatalf("after complete: %+v", u)
		}

		var props struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: "/properties", token: owner}, 200, &props)
		var sub struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Files  []struct {
				ID string `json:"id"`
			} `json:"files"`
		}
		cl.json(call{method: "POST", path: "/submissions", token: owner, body: map[string]string{"propertyId": props.Items[0].ID}}, 201, &sub)
		var f struct {
			ID       string `json:"id"`
			Filename string `json:"filename"`
		}
		cl.json(call{method: "POST", path: "/submissions/" + sub.ID + "/files", token: owner, body: map[string]string{"uploadId": u.ID}}, 201, &f)
		cl.json(call{method: "POST", path: "/submissions/" + sub.ID + "/files", token: owner, body: map[string]string{"uploadId": u.ID}}, 200, nil)
		res, body := cl.do(call{method: "GET", path: "/submissions/" + sub.ID + "/files/" + f.ID + "/content", token: owner})
		if res.StatusCode != http.StatusOK || len(body) != len(data) || !strings.Contains(res.Header.Get("Content-Disposition"), "Mutation") {
			t.Fatalf("file content: %d %d %q", res.StatusCode, len(body), res.Header.Get("Content-Disposition"))
		}
		cl.json(call{method: "POST", path: "/submissions/" + sub.ID + "/submit", token: owner}, 200, &sub)
		if sub.Status != "submitted" || len(sub.Files) != 1 {
			t.Fatalf("submitted: %+v", sub)
		}
		var subs struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: "/submissions?status=submitted", token: owner}, 200, &subs)
		if len(subs.Items) != 2 {
			t.Fatalf("owner has %d submitted, want 2 (seed + this)", len(subs.Items))
		}

		cl.problem(call{method: "GET", path: "/review/queue", token: owner}, 403, "forbidden")
		cl.json(call{method: "GET", path: "/review/queue", token: reviewer}, 200, nil)
		var claimed struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		cl.json(call{method: "POST", path: "/review/claim-next", token: reviewer}, 200, &claimed)
		if claimed.Status != "in_review" {
			t.Fatalf("claimed: %+v", claimed)
		}
		cl.json(call{method: "POST", path: "/review/" + claimed.ID + "/decision", token: reviewer,
			body: map[string]string{"outcome": "needs_info", "reason": "Please add the second page (sample)."}}, 200, &claimed)
		if claimed.Status != "needs_info" {
			t.Fatalf("decision: %+v", claimed)
		}
	})

	t.Run("search requests", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		var sr struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		cl.json(call{method: "POST", path: "/search-requests", token: associate,
			body: map[string]string{"addressText": "Flat 9, 1 Test Street (fictional)"}}, 201, &sr)
		cl.json(call{method: "POST", path: "/search-requests/" + sr.ID + "/cancel", token: associate}, 200, &sr)
		if sr.Status != "cancelled" {
			t.Fatalf("cancel: %+v", sr)
		}
		tok := tokenFor("seed-records", "aal2", "")
		cl.json(call{method: "GET", path: "/sourcing/queue", token: tok}, 200, nil)
		cl.json(call{method: "GET", path: "/source-systems", token: tok}, 200, nil)
		cl.json(call{method: "GET", path: "/localities?q=Ward", token: associate}, 200, nil)
		cl.json(call{method: "GET", path: "/identifier-schemes", token: associate}, 200, nil)
	})

	t.Run("organisations and invitations", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		cl.problem(call{method: "GET", path: "/organisations", token: advocate}, 403, "forbidden")
		var orgs struct {
			Items []struct {
				ID        string `json:"id"`
				ShortCode string `json:"shortCode"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: "/organisations?q=Demo", token: admin}, 200, &orgs)
		var firmID string
		for _, o := range orgs.Items {
			if o.ShortCode == "DEMO_CHAMBERS" {
				firmID = o.ID
			}
		}
		if firmID == "" {
			t.Fatal("DEMO_CHAMBERS not listed")
		}
		var created struct {
			ID string `json:"id"`
		}
		cl.json(call{method: "POST", path: "/organisations", token: admin, body: map[string]string{"kind": "lender", "legalName": "Sample Lender Ltd (fictional)"}}, 201, &created)
		cl.json(call{method: "GET", path: "/organisations/" + created.ID, token: admin}, 200, nil)

		base := "/organisations/" + firmID
		cl.problem(call{method: "POST", path: base + "/invitations", token: associate, body: map[string]string{"email": "x@example.test", "role": "customer_member"}}, 403, "forbidden")
		var inv struct {
			Invitation struct {
				ID string `json:"id"`
			} `json:"invitation"`
			JoinPath string `json:"joinPath"`
		}
		cl.json(call{method: "POST", path: base + "/invitations", token: advocate, body: map[string]string{"email": "New.Joiner@Example.test", "role": "customer_member"}}, 201, &inv)
		token := strings.TrimPrefix(inv.JoinPath, "/join/")
		var preview struct {
			OrganisationName string `json:"organisationName"`
			EmailMasked      string `json:"emailMasked"`
		}
		cl.json(call{method: "GET", path: "/public/invitations/lookup?token=" + token}, 200, &preview)
		if strings.Contains(preview.EmailMasked, "joiner") {
			t.Fatalf("lookup must mask the email: %q", preview.EmailMasked)
		}
		cl.problem(call{method: "GET", path: "/public/invitations/lookup?token=" + strings.Repeat("A", 43)}, 404, "invitation_invalid")

		joiner := "11111111-2222-4333-8444-555555555555"
		cl.problem(call{method: "POST", path: "/invitations/accept", token: tokenFor(joiner, "aal1", "someone.else@example.test"),
			body: map[string]string{"token": token, "displayName": "New Joiner"}}, 403, "invitation_email_mismatch")
		cl.problem(call{method: "POST", path: "/invitations/accept", token: advocate,
			body: map[string]string{"token": token, "displayName": "Advocate"}}, 403, "invitation_email_mismatch")
		jt := tokenFor(joiner, "aal1", "new.joiner@example.test")
		cl.problem(call{method: "GET", path: "/me", token: jt}, 403, "no_membership")

		// With the identity provider's user table in this database (Supabase),
		// its email_confirmed_at wins over a token that claims email_verified.
		installFakeAuthUsers(t, a, joiner, "new.joiner@example.test")
		cl.problem(call{method: "POST", path: "/invitations/accept", token: jt, body: map[string]string{"token": token, "displayName": "New Joiner"}}, 403, "email_not_verified")
		if _, err := a.Pool.Exec(ctx, `UPDATE auth.users SET email_confirmed_at = now() WHERE id = $1`, joiner); err != nil {
			t.Fatal(err)
		}
		var me struct {
			Organisation struct {
				ID string `json:"id"`
			} `json:"organisation"`
			Role string `json:"role"`
		}
		cl.json(call{method: "POST", path: "/invitations/accept", token: jt, body: map[string]string{"token": token, "displayName": "New Joiner"}}, 201, &me)
		if me.Organisation.ID != firmID || me.Role != "customer_member" {
			t.Fatalf("accepted me = %+v", me)
		}
		cl.problem(call{method: "POST", path: "/invitations/accept", token: jt, body: map[string]string{"token": token, "displayName": "Again"}}, 404, "invitation_invalid")
		var members struct {
			Items []struct {
				ActorID string `json:"actorId"`
				Role    string `json:"role"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: base + "/members", token: advocate}, 200, &members)
		var joinerActor string
		for _, m := range members.Items {
			if m.Role == "customer_member" {
				joinerActor = m.ActorID
			}
		}
		if len(members.Items) != 3 || joinerActor == "" {
			t.Fatalf("members = %+v", members)
		}
		var invs struct {
			Items []struct {
				Status string  `json:"status"`
				Email  *string `json:"email"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: base + "/invitations?status=accepted", token: advocate}, 200, &invs)
		if len(invs.Items) != 1 || invs.Items[0].Email != nil {
			t.Fatalf("accepted invitations keep no email: %+v", invs)
		}
		cl.json(call{method: "POST", path: base + "/members/" + joinerActor + "/deactivate", token: advocate}, 200, nil)
		cl.problem(call{method: "GET", path: "/me", token: jt}, 403, "account_inactive")
		// The last administrator cannot be removed or demoted, not even by
		// platform staff.
		var adv struct {
			Actor struct {
				ID string `json:"id"`
			} `json:"actor"`
		}
		cl.json(call{method: "GET", path: "/me", token: advocate}, 200, &adv)
		cl.problem(call{method: "PATCH", path: base + "/members/" + adv.Actor.ID, token: admin, body: map[string]string{"role": "customer_member"}}, 409, "last_admin")
		cl.problem(call{method: "POST", path: base + "/members/" + adv.Actor.ID + "/deactivate", token: advocate}, 409, "self_action")
		cl.problem(call{method: "POST", path: base + "/members/" + adv.Actor.ID + "/deactivate", token: other}, 404, "not_found")
	})

	t.Run("access requests and rate limits", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		req := map[string]string{"name": "Sample Person", "email": "sample.person@example.test", "organisation": "Sample Bank (fictional)", "segment": "lender"}
		cl.json(call{method: "POST", path: "/public/access-requests", body: req}, 202, nil)
		bot := map[string]string{"name": "Bot", "email": "bot@example.test", "organisation": "Bots", "segment": "other", "website": "http://spam.example"}
		cl.json(call{method: "POST", path: "/public/access-requests", body: bot}, 202, nil)
		cl.problem(call{method: "POST", path: "/public/access-requests", body: map[string]string{"name": "x"}, malformed: true}, 422, "validation_failed")
		var list struct {
			Items []struct {
				ID    string `json:"id"`
				Email string `json:"email"`
			} `json:"items"`
		}
		cl.problem(call{method: "GET", path: "/access-requests", token: advocate}, 403, "forbidden")
		cl.json(call{method: "GET", path: "/access-requests?status=new", token: admin}, 200, &list)
		if len(list.Items) != 1 || list.Items[0].Email != "sample.person@example.test" {
			t.Fatalf("honeypot submissions must be dropped: %+v", list)
		}
		var tri struct {
			Status string `json:"status"`
		}
		cl.json(call{method: "POST", path: "/access-requests/" + list.Items[0].ID + "/triage", token: admin, body: map[string]string{"status": "contacted", "note": "Called back."}}, 200, &tri)
		if tri.Status != "contacted" {
			t.Fatalf("triage: %+v", tri)
		}
		// The limit is 5 an hour per address; this test has used 3.
		var res *http.Response
		for range 3 {
			res, _ = cl.do(call{method: "POST", path: "/public/access-requests", body: req})
		}
		if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
			t.Fatalf("6th access request = %d (Retry-After %q), want 429", res.StatusCode, res.Header.Get("Retry-After"))
		}
	})

	t.Run("properties, sourcing and the rest", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		records := tokenFor("seed-records", "aal2", "")
		var locs struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: "/localities?q=Ward%20999", token: associate}, 200, &locs)
		if len(locs.Items) != 1 {
			t.Fatalf("localities = %+v", locs)
		}
		newProp := map[string]string{"kind": "flat", "label": "Flat 7C (fictional)", "localityId": locs.Items[0].ID,
			"identifierScheme": "kmc_assessee_no", "identifierValue": "110999000077"}
		var prop struct {
			ID      string `json:"id"`
			Existed bool   `json:"existed"`
		}
		res := cl.json(call{method: "POST", path: "/properties", token: associate, body: newProp}, 201, &prop)
		if res.Header.Get("Location") != "/api/v1/properties/"+prop.ID {
			t.Fatalf("Location = %q", res.Header.Get("Location"))
		}
		cl.json(call{method: "POST", path: "/properties", token: advocate, body: newProp}, 200, &prop)
		if !prop.Existed {
			t.Fatal("same identifier should link the existing property")
		}
		cl.json(call{method: "GET", path: "/properties/" + prop.ID, token: associate}, 200, nil)
		cl.problem(call{method: "GET", path: "/properties/" + prop.ID, token: other}, 404, "not_found")

		var sr struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		cl.json(call{method: "POST", path: "/search-requests", token: associate, body: map[string]string{"propertyId": prop.ID, "priority": "express"}}, 201, &sr)
		cl.json(call{method: "GET", path: "/search-requests?status=open", token: associate}, 200, nil)
		cl.json(call{method: "GET", path: "/search-requests/" + sr.ID, token: associate}, 200, nil)
		cl.json(call{method: "POST", path: "/sourcing/" + sr.ID + "/start", token: records, body: map[string]string{"propertyId": prop.ID, "route": "certified_copy"}}, 200, &sr)
		if sr.Status != "sourcing" {
			t.Fatalf("start: %+v", sr)
		}
		pdf := testutil.PDF("sourced over http")
		var u struct {
			ID string `json:"id"`
		}
		cl.json(call{method: "POST", path: "/uploads", token: records, body: map[string]any{"filename": "assessment.pdf", "size": len(pdf)}}, 201, &u)
		cl.json(call{method: "PUT", path: "/uploads/" + u.ID + "/parts/1", token: records, body: pdf}, 200, nil)
		cl.json(call{method: "POST", path: "/uploads/" + u.ID + "/complete", token: records}, 200, nil)
		ingest := map[string]string{"uploadId": u.ID, "sourceSystem": "kmc_assessment", "title": "KMC assessment record (sample)",
			"retrievalMethod": "certified_copy", "sourceRecordRef": "110999000077", "recordAsOf": "2025-01-01", "searchRequestId": sr.ID}
		var doc struct {
			ID string `json:"id"`
		}
		cl.json(call{method: "POST", path: "/properties/" + prop.ID + "/sourced-documents", token: records, body: ingest}, 201, &doc)
		var again struct {
			ID string `json:"id"`
		}
		cl.json(call{method: "POST", path: "/properties/" + prop.ID + "/sourced-documents", token: records, body: ingest}, 200, &again)
		if again.ID != doc.ID {
			t.Fatal("a retried ingest must return the same document")
		}
		cl.problem(call{method: "POST", path: "/properties/" + prop.ID + "/sourced-documents", token: associate, body: ingest}, 403, "forbidden")
		cl.json(call{method: "POST", path: "/sourcing/" + sr.ID + "/close", token: records, body: map[string]any{"outcome": "fulfilled", "sourcingCostPaise": 50000}}, 200, &sr)
		if sr.Status != "fulfilled" {
			t.Fatalf("close: %+v", sr)
		}
		var pdocs docPage
		cl.json(call{method: "GET", path: "/properties/" + prop.ID + "/documents", token: associate}, 200, &pdocs)
		if len(pdocs.Items) != 1 || pdocs.Items[0].ID != doc.ID {
			t.Fatalf("property documents = %+v", pdocs)
		}

		// An abandoned upload can be removed.
		cl.json(call{method: "POST", path: "/uploads", token: associate, body: map[string]any{"filename": "x.pdf", "size": 10}}, 201, &u)
		res, _ = cl.do(call{method: "DELETE", path: "/uploads/" + u.ID, token: associate})
		if res.StatusCode != http.StatusNoContent {
			t.Fatalf("abort = %d", res.StatusCode)
		}
		cl.problem(call{method: "GET", path: "/uploads/" + u.ID, token: associate}, 404, "not_found")

		// A draft can be withdrawn.
		var sub struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		cl.json(call{method: "POST", path: "/submissions", token: associate, body: map[string]string{"propertyId": prop.ID}}, 201, &sub)
		cl.json(call{method: "POST", path: "/submissions/" + sub.ID + "/withdraw", token: associate}, 200, &sub)
		cl.json(call{method: "GET", path: "/submissions/" + sub.ID, token: associate}, 200, &sub)
		if sub.Status != "withdrawn" {
			t.Fatalf("withdraw: %+v", sub)
		}

		// Claim and release a queued submission.
		var queue struct {
			Items []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: "/review/queue", token: reviewer}, 200, &queue)
		var queued string
		for _, q := range queue.Items {
			if q.Status == "submitted" {
				queued = q.ID
			}
		}
		if queued == "" {
			t.Fatalf("queue has nothing submitted: %+v", queue)
		}
		cl.json(call{method: "POST", path: "/review/" + queued + "/claim", token: reviewer}, 200, nil)
		cl.problem(call{method: "POST", path: "/review/" + queued + "/claim", token: reviewer}, 409, "conflict")
		cl.json(call{method: "POST", path: "/review/" + queued + "/release", token: reviewer}, 200, nil)

		// Invitations can be revoked; organisations deactivated and back.
		var org struct {
			ID       string `json:"id"`
			IsActive bool   `json:"isActive"`
		}
		cl.json(call{method: "POST", path: "/organisations", token: admin, body: map[string]string{"kind": "broker", "legalName": "Sample Brokers (fictional)", "shortCode": "SAMPLE_BRK"}}, 201, &org)
		var inv struct {
			Invitation struct {
				ID string `json:"id"`
			} `json:"invitation"`
		}
		cl.json(call{method: "POST", path: "/organisations/" + org.ID + "/invitations", token: admin, body: map[string]string{"email": "broker.admin@example.test", "role": "customer_admin"}}, 201, &inv)
		var revoked struct {
			Status string `json:"status"`
		}
		cl.json(call{method: "POST", path: "/organisations/" + org.ID + "/invitations/" + inv.Invitation.ID + "/revoke", token: admin}, 200, &revoked)
		if revoked.Status != "revoked" {
			t.Fatalf("revoke: %+v", revoked)
		}
		cl.json(call{method: "POST", path: "/organisations/" + org.ID + "/deactivate", token: admin}, 200, &org)
		if org.IsActive {
			t.Fatal("deactivate")
		}
		cl.json(call{method: "POST", path: "/organisations/" + org.ID + "/reactivate", token: admin}, 200, &org)
		if !org.IsActive {
			t.Fatal("reactivate")
		}
		var reqs struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: "/access-requests", token: admin}, 200, &reqs)
		cl.json(call{method: "GET", path: "/access-requests/" + reqs.Items[0].ID, token: admin}, 200, nil)
	})

	t.Run("billing", func(t *testing.T) {
		cl := &client{t: t, base: cl.base, c: cl.c}
		var me struct {
			Organisation struct {
				ID string `json:"id"`
			} `json:"organisation"`
		}
		cl.json(call{method: "GET", path: "/me", token: advocate}, 200, &me)
		org := me.Organisation.ID
		credits := "/organisations/" + org + "/credits"

		var acct struct {
			Balance         int64  `json:"balance"`
			ActivePolicy    string `json:"activePolicy"`
			PaymentsEnabled bool   `json:"paymentsEnabled"`
		}
		cl.json(call{method: "GET", path: credits, token: associate}, 200, &acct)
		if acct.Balance != 0 || acct.ActivePolicy != "free" || !acct.PaymentsEnabled {
			t.Fatalf("account = %+v", acct)
		}
		cl.problem(call{method: "GET", path: credits, token: other}, 404, "not_found")
		cl.problem(call{method: "GET", path: credits}, 401, "unauthenticated")

		// Staff grant; customers cannot.
		key := map[string]string{"Idempotency-Key": "http-grant-0001"}
		grant := map[string]any{"kind": "grant", "amount": 7, "reason": "pilot allowance"}
		cl.problem(call{method: "POST", path: credits + "/entries", token: advocate, header: key, body: grant}, 403, "forbidden")
		cl.problem(call{method: "POST", path: credits + "/entries", token: admin, body: grant, malformed: true}, 422, "idempotency_key_required")
		cl.json(call{method: "POST", path: credits + "/entries", token: admin, header: key, body: grant}, 201, nil)
		cl.json(call{method: "POST", path: credits + "/entries", token: admin, header: key, body: grant}, 200, nil)
		cl.problem(call{method: "POST", path: credits + "/entries", token: admin, header: map[string]string{"Idempotency-Key": "http-grant-0002"},
			body: map[string]any{"kind": "expiry", "amount": -8, "reason": "too much"}}, 409, "insufficient_credits")
		var entries struct {
			Items []struct {
				Kind         string  `json:"kind"`
				Amount       int64   `json:"amount"`
				BalanceAfter int64   `json:"balanceAfter"`
				Reason       *string `json:"reason"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: credits + "/entries", token: associate}, 200, &entries)
		if len(entries.Items) != 1 || entries.Items[0].Amount != 7 || entries.Items[0].BalanceAfter != 7 || entries.Items[0].Reason != nil {
			t.Fatalf("customer view of entries = %+v", entries)
		}
		cl.json(call{method: "GET", path: credits + "/entries?limit=1", token: admin}, 200, nil)

		// Packs: nothing for sale until staff enable one.
		var packs struct {
			Items []struct {
				Code string `json:"code"`
			} `json:"items"`
		}
		cl.json(call{method: "GET", path: "/billing/packs", token: advocate}, 200, &packs)
		if len(packs.Items) != 0 {
			t.Fatalf("customers see %d inactive packs", len(packs.Items))
		}
		cl.json(call{method: "GET", path: "/billing/packs", token: admin}, 200, &packs)
		if len(packs.Items) != 3 {
			t.Fatalf("staff see %d packs, want the 3 placeholders", len(packs.Items))
		}
		pack := map[string]any{"label": "Starter", "credits": 10, "pricePaise": 500000, "isActive": true}
		cl.problem(call{method: "PUT", path: "/billing/packs/starter", token: advocate, body: pack}, 403, "forbidden")
		cl.json(call{method: "PUT", path: "/billing/packs/starter", token: admin, body: pack}, 200, nil)

		// Purchase, then the provider's signed webhook adds the credits.
		buy := map[string]any{"packCode": "starter"}
		bkey := map[string]string{"Idempotency-Key": "http-buy-0001"}
		cl.problem(call{method: "POST", path: credits + "/purchases", token: associate, header: bkey, body: buy}, 403, "forbidden")
		var purchase struct {
			ID              string `json:"id"`
			ProviderOrderID string `json:"providerOrderId"`
			Status          string `json:"status"`
		}
		cl.json(call{method: "POST", path: credits + "/purchases", token: advocate, header: bkey, body: buy}, 201, &purchase)
		cl.json(call{method: "POST", path: credits + "/purchases", token: advocate, header: bkey, body: buy}, 200, nil)
		cl.json(call{method: "GET", path: credits + "/purchases", token: associate}, 200, nil)

		event := fmt.Sprintf(`{"id":"evt_http_1","type":"payment.captured","orderId":%q,"amountPaise":500000,"currency":"INR"}`, purchase.ProviderOrderID)
		sig := map[string]string{billing.StubSignatureHeader: billing.NewStubProvider(stubSecret).Sign([]byte(event))}
		cl.problem(call{method: "POST", path: "/webhooks/payments/stub", body: event, header: map[string]string{billing.StubSignatureHeader: "00"}}, 401, "unauthenticated")
		cl.problem(call{method: "POST", path: "/webhooks/payments/nope", body: event, header: sig}, 404, "not_found")
		var hook struct {
			Status string `json:"status"`
		}
		cl.json(call{method: "POST", path: "/webhooks/payments/stub", body: event, header: sig}, 200, &hook)
		if hook.Status != "applied" {
			t.Fatalf("webhook = %+v", hook)
		}
		cl.json(call{method: "POST", path: "/webhooks/payments/stub", body: event, header: sig}, 200, &hook)
		if hook.Status != "duplicate" {
			t.Fatalf("repeat webhook = %+v", hook)
		}
		cl.json(call{method: "GET", path: credits, token: associate}, 200, &acct)
		if acct.Balance != 17 {
			t.Fatalf("balance after purchase = %d, want 17", acct.Balance)
		}
	})

	// Every operation in the spec must have been called at least once.
	t.Run("coverage", func(t *testing.T) {
		var missing []string
		for _, item := range cl.c.doc.Paths.Map() {
			for _, op := range item.Operations() {
				if !cl.c.seen[op.OperationID] {
					missing = append(missing, op.OperationID)
				}
			}
		}
		if len(missing) > 0 {
			t.Errorf("operations never exercised over HTTP: %v", missing)
		}
	})
}

// installFakeAuthUsers creates a minimal auth.users (the Supabase shape the
// 00021 function reads) holding one unconfirmed user, then re-runs 00021 so
// the function switches to it.
func installFakeAuthUsers(t *testing.T, a *app.App, subject, email string) {
	t.Helper()
	ctx := context.Background()
	if _, err := a.Pool.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS auth;
		CREATE TABLE IF NOT EXISTS auth.users (id uuid PRIMARY KEY, email text, email_confirmed_at timestamptz, deleted_at timestamptz)`); err != nil {
		t.Fatalf("fake auth.users: %v", err)
	}
	if _, err := a.Pool.Exec(ctx, `INSERT INTO auth.users (id, email) VALUES ($1, $2)`, subject, email); err != nil {
		t.Fatal(err)
	}
	src, err := dbmig.Migrations.ReadFile("migrations/00021_idp_email_status.sql")
	if err != nil {
		t.Fatal(err)
	}
	up := strings.SplitN(string(src), "-- +goose Down", 2)[0]
	up = strings.NewReplacer("-- +goose StatementBegin", "", "-- +goose StatementEnd", "").Replace(up)
	if _, err := a.Pool.Exec(ctx, up); err != nil {
		t.Fatalf("re-run 00021: %v", err)
	}
}
