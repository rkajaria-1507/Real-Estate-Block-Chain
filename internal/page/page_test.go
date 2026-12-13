package page

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRoundTripAndBuild(t *testing.T) {
	type key struct {
		At time.Time `json:"a"`
		ID string    `json:"i"`
	}
	r := httptest.NewRequest(http.MethodGet, "/x?limit=2", nil)
	p, err := FromRequest(r)
	if err != nil || p.Limit != 2 || p.Fetch() != 3 {
		t.Fatalf("params: %+v %v", p, err)
	}
	pg := Build([]int{1, 2, 3}, p, func(i int) any { return key{ID: "k", At: time.Unix(int64(i), 0).UTC()} })
	if len(pg.Items) != 2 || pg.NextCursor == nil {
		t.Fatalf("page: %+v", pg)
	}
	p.Cursor = *pg.NextCursor
	var k key
	if ok, err := p.Decode(&k); !ok || err != nil || k.At.Unix() != 2 {
		t.Fatalf("decode: %v %v %+v", ok, err, k)
	}
	if last := Build([]int{}, p, nil); last.NextCursor != nil || last.Items == nil {
		t.Fatal("empty page must have [] items and no cursor")
	}
}

func TestBadParams(t *testing.T) {
	for _, q := range []string{"limit=0", "limit=101", "limit=x"} {
		if _, err := FromRequest(httptest.NewRequest(http.MethodGet, "/x?"+q, nil)); err == nil {
			t.Errorf("%s accepted", q)
		}
	}
	p := Params{Cursor: "garbage"}
	var v any
	if _, err := p.Decode(&v); err == nil {
		t.Error("garbage cursor accepted")
	}
}
