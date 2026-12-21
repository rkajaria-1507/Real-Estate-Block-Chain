// Package ratelimit is a fixed-window rate limiter kept in Postgres.
//
// Serverless instances share no memory, so an in-process limiter gives an
// attacker one budget per warm instance. Here every instance bumps the same
// row (bucket, sha256(key), window start) with one UPSERT. Fixed windows
// allow a burst of up to 2x the limit across a window edge; for abuse
// protection of public endpoints that is an acceptable trade for one
// round-trip and no extra infrastructure.
package ratelimit

import (
	"context"
	"crypto/sha256"
	"time"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// Rule is a budget: Limit events per Window for each key in Bucket.
type Rule struct {
	Bucket string
	Limit  int
	Window time.Duration
}

// Rules used by the API. Keys are client IPs unless noted.
var (
	PublicCheck      = Rule{Bucket: "public.check", Limit: 30, Window: time.Minute}
	PublicRead       = Rule{Bucket: "public.read", Limit: 120, Window: time.Minute}
	AccessRequest    = Rule{Bucket: "public.access_request", Limit: 5, Window: time.Hour}
	InvitationLookup = Rule{Bucket: "invitation.lookup", Limit: 20, Window: 10 * time.Minute}
	InvitationAccept = Rule{Bucket: "invitation.accept", Limit: 10, Window: 10 * time.Minute} // key: subject
	UploadCreate     = Rule{Bucket: "upload.create", Limit: 60, Window: time.Hour}            // key: actor
	UploadPart       = Rule{Bucket: "upload.part", Limit: 600, Window: time.Hour}             // key: actor
	PurchaseCreate   = Rule{Bucket: "billing.purchase", Limit: 20, Window: time.Hour}         // key: actor
)

// Limiter counts events in iam.rate_limit.
type Limiter struct {
	q   db.DBTX
	now func() time.Time
}

// New builds a limiter.
func New(q db.DBTX) *Limiter { return &Limiter{q: q, now: time.Now} }

// WithClock replaces the clock (tests).
func (l *Limiter) WithClock(now func() time.Time) *Limiter { c := *l; c.now = now; return &c }

// Allow records one event for key under rule. Over budget it returns a
// rate_limited error carrying how long until the window resets.
func (l *Limiter) Allow(ctx context.Context, rule Rule, key string) error {
	now := l.now().UTC()
	start := now.Truncate(rule.Window)
	h := sha256.Sum256([]byte(key))
	var hits int
	err := l.q.QueryRow(ctx, `
		INSERT INTO iam.rate_limit (bucket, key_hash, window_start, hits) VALUES ($1, $2, $3, 1)
		ON CONFLICT (bucket, key_hash, window_start) DO UPDATE SET hits = iam.rate_limit.hits + 1
		RETURNING hits`, rule.Bucket, h[:], start).Scan(&hits)
	if err != nil {
		return err
	}
	if hits > rule.Limit {
		return apperr.RateLimited(start.Add(rule.Window).Sub(now))
	}
	return nil
}

// Cleanup deletes windows that ended more than a day ago (no rule has a
// longer window).
func (l *Limiter) Cleanup(ctx context.Context) (int64, error) {
	tag, err := l.q.Exec(ctx, `DELETE FROM iam.rate_limit WHERE window_start < $1`, l.now().Add(-25*time.Hour))
	return tag.RowsAffected(), err
}
