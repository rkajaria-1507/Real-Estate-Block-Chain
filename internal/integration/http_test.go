package integration

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/httpapi"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/seed"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/testutil"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/web"
)

const demoPassword = "seed-password-for-tests"

// The seed drives every service; running it is itself an end-to-end test.
func TestSeedAndHTTPSurface(t *testing.T) {
	a := testutil.NewApp(t, testutil.Config(t))
	ctx := context.Background()
	done, err := seed.Run(ctx, a, demoPassword)
	if err != nil || !done {
		t.Fatalf("seed: done=%v err=%v", done, err)
	}
	if again, err := seed.Run(ctx, a, demoPassword); err != nil || again {
		t.Fatalf("seed must be idempotent: %v %v", again, err)
	}
	pages, err := web.New(a)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler(httpapi.New(a).Routes(), pages.Routes()))
	defer srv.Close()

	// ---- JSON API
	tok := apiLogin(t, srv.URL, "associate@demo.local")
	var lib struct {
		Items []struct {
			ID       string `json:"id"`
			Unlocked bool   `json:"unlocked"`
		} `json:"items"`
	}
	apiGet(t, srv.URL+"/api/v1/documents", tok, http.StatusOK, &lib)
	if len(lib.Items) != 7 {
		t.Fatalf("firm should see 7 documents, saw %d", len(lib.Items))
	}
	apiGet(t, srv.URL+"/api/v1/ledger/head", tok, http.StatusForbidden, nil)
	apiGet(t, srv.URL+"/api/v1/documents/not-a-uuid", tok, http.StatusNotFound, nil)
	apiGet(t, srv.URL+"/api/v1/documents", "", http.StatusUnauthorized, nil)

	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/documents/"+lib.Items[0].ID+"/unlock", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := http.DefaultClient.Do(req)
	if err != nil || res.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unlock without Idempotency-Key should be 422, got %v %v", res.StatusCode, err)
	}
	res.Body.Close()

	other := apiLogin(t, srv.URL, "otherfirm@demo.local")
	apiGet(t, srv.URL+"/api/v1/documents/"+lib.Items[0].ID, other, http.StatusNotFound, nil)

	staff := apiLogin(t, srv.URL, "admin@demo.local")
	var verify struct {
		Intact bool `json:"intact"`
	}
	apiGet(t, srv.URL+"/api/v1/ledger/verify", staff, http.StatusOK, &verify)
	if !verify.Intact {
		t.Fatal("ledger should verify after seeding")
	}

	// ---- Web: login, then a POST without the CSRF token is refused.
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err = c.PostForm(srv.URL+"/login", url.Values{"email": {"advocate@demo.local"}, "password": {demoPassword}})
	if err != nil || res.StatusCode != http.StatusSeeOther {
		t.Fatalf("web login: %v %v", res.StatusCode, err)
	}
	res.Body.Close()
	res, _ = c.Get(srv.URL + "/app")
	if res.StatusCode != http.StatusOK {
		t.Fatalf("dashboard: %d", res.StatusCode)
	}
	res.Body.Close()
	res, _ = c.PostForm(srv.URL+"/app/properties", url.Values{"kind": {"flat"}, "label": {"x"}})
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("POST without CSRF token should be 403, got %d", res.StatusCode)
	}
	res.Body.Close()
	res, _ = c.Get(srv.URL + "/staff/review")
	if res.StatusCode != http.StatusForbidden {
		t.Fatalf("customer on the review queue should be 403, got %d", res.StatusCode)
	}
	res.Body.Close()
	// open redirect via ?next= is neutralised
	res, _ = (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).
		PostForm(srv.URL+"/login", url.Values{"email": {"advocate@demo.local"}, "password": {demoPassword}, "next": {"//evil.example"}})
	if loc := res.Header.Get("Location"); loc != "/app" {
		t.Fatalf("open redirect: Location = %q", loc)
	}
	res.Body.Close()
}

func apiLogin(t *testing.T, base, email string) string {
	t.Helper()
	res, err := http.Post(base+"/api/v1/auth/login", "application/json",
		strings.NewReader(`{"email":"`+email+`","password":"`+demoPassword+`"}`))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("api login %s: %v %v", email, res.StatusCode, err)
	}
	defer res.Body.Close()
	var out struct{ Token string }
	_ = json.NewDecoder(res.Body).Decode(&out)
	return out.Token
}

func apiGet(t *testing.T, u, tok string, want int, into any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, u, nil)
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		t.Fatalf("GET %s = %d, want %d", u, res.StatusCode, want)
	}
	if into != nil {
		if err := json.NewDecoder(res.Body).Decode(into); err != nil {
			t.Fatal(err)
		}
	}
}
