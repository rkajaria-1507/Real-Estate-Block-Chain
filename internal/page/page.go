// Package page implements opaque cursor (keyset) pagination.
//
// A cursor is the sort key of the last row of a page, JSON-encoded and
// base64url'd behind a version prefix. It is opaque to clients by contract,
// not by secrecy: a forged cursor can only move the starting point inside
// the set the caller may already see, because every query keeps its access
// filter in the WHERE clause.
package page

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
)

// Limits for every list endpoint.
const (
	DefaultLimit = 25
	MaxLimit     = 100
	maxCursorLen = 512
	prefix       = "c1."
)

// Params is a page request.
type Params struct {
	Limit  int
	Cursor string // raw, possibly empty
}

// FromRequest reads ?limit= and ?cursor=.
func FromRequest(r *http.Request) (Params, error) {
	p := Params{Limit: DefaultLimit}
	q := r.URL.Query()
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > MaxLimit {
			return p, apperr.BadRequest("limit must be a whole number from 1 to %d", MaxLimit)
		}
		p.Limit = n
	}
	p.Cursor = q.Get("cursor")
	if len(p.Cursor) > maxCursorLen {
		return p, apperr.BadRequest("cursor is not valid")
	}
	return p, nil
}

// Decode unpacks the cursor into dst. It returns false for an empty cursor
// (the first page).
func (p Params) Decode(dst any) (bool, error) {
	if p.Cursor == "" {
		return false, nil
	}
	raw, ok := strings.CutPrefix(p.Cursor, prefix)
	if !ok {
		return false, apperr.BadRequest("cursor is not valid")
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return false, apperr.BadRequest("cursor is not valid")
	}
	if err := json.Unmarshal(b, dst); err != nil {
		return false, apperr.BadRequest("cursor is not valid")
	}
	return true, nil
}

// Fetch is the number of rows to query: one more than the limit tells
// whether another page exists without a count.
func (p Params) Fetch() int { return p.Limit + 1 }

// Encode packs a sort key into a cursor.
func Encode(key any) string {
	b, err := json.Marshal(key)
	if err != nil {
		panic("page: cursor key must marshal: " + err.Error())
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b)
}

// Page is one page of results, in the JSON shape every list endpoint uses.
type Page[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

// Build trims rows (queried with Fetch) to the limit and sets the next
// cursor from the last returned row's key.
func Build[T any](rows []T, p Params, key func(T) any) Page[T] {
	out := Page[T]{Items: rows}
	if len(rows) > p.Limit {
		out.Items = rows[:p.Limit]
		c := Encode(key(out.Items[len(out.Items)-1]))
		out.NextCursor = &c
	}
	if out.Items == nil {
		out.Items = []T{}
	}
	return out
}

// Map converts the items of a page.
func Map[T, U any](p Page[T], f func(T) U) Page[U] {
	out := Page[U]{Items: make([]U, len(p.Items)), NextCursor: p.NextCursor}
	for i, it := range p.Items {
		out.Items[i] = f(it)
	}
	return out
}
